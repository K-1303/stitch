"""Embedded Stitch server — auto-starts the Go binary as a subprocess."""

from __future__ import annotations

import atexit
import logging
import os
import platform
import shutil
import socket
import subprocess
import sys
import tempfile
import time
from pathlib import Path

import httpx

logger = logging.getLogger("stitch.server")

# Map (system, machine) to the binary name we ship inside stitch/_bin/
_BINARY_MAP = {
    ("Linux", "x86_64"): "stitch-linux-amd64",
    ("Linux", "aarch64"): "stitch-linux-arm64",
    ("Darwin", "x86_64"): "stitch-darwin-amd64",
    ("Darwin", "arm64"): "stitch-darwin-arm64",
}


def _find_binary() -> Path:
    """Locate the bundled Stitch binary for the current platform."""
    system = platform.system()
    machine = platform.machine()
    name = _BINARY_MAP.get((system, machine))

    if name is None:
        raise RuntimeError(
            f"No bundled Stitch binary for {system}/{machine}. "
            f"Please run the server manually and pass base_url to Client()."
        )

    # 1. Check bundled location (inside the installed package)
    pkg_dir = Path(__file__).parent
    bundled = pkg_dir / "_bin" / name
    if bundled.exists():
        return bundled

    # 2. Check if 'stitch' is on PATH (for development / manual installs)
    on_path = shutil.which("stitch")
    if on_path:
        return Path(on_path)

    raise FileNotFoundError(
        f"Stitch binary not found. Expected at {bundled} or on PATH.\n"
        f"For development, build with: go build -o sdk/python/stitch/_bin/{name} ./cmd/stitch"
    )


def _free_port() -> int:
    """Find a free TCP port on localhost."""
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class EmbeddedServer:
    """Manages a Stitch server subprocess.

    Usage:
        server = EmbeddedServer()   # starts on a random port
        url = server.url            # "http://127.0.0.1:<port>"
        server.stop()               # or let atexit handle it
    """

    def __init__(self, port: int | None = None, db_path: str | None = None):
        self._port = port or _free_port()
        self._db_path = db_path or os.path.join(
            tempfile.gettempdir(), f"stitch_{os.getpid()}.db"
        )
        self._process: subprocess.Popen | None = None
        self._start()

    @property
    def url(self) -> str:
        return f"http://127.0.0.1:{self._port}"

    def _start(self):
        binary = _find_binary()

        # Make sure the binary is executable
        if not os.access(binary, os.X_OK):
            os.chmod(binary, 0o755)

        cmd = [
            str(binary),
            "server", "start",
            "--port", str(self._port),
            "--db", self._db_path,
        ]

        logger.info("starting embedded server: %s", " ".join(cmd))

        self._process = subprocess.Popen(
            cmd,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        )

        # Register cleanup
        atexit.register(self.stop)

        # Wait for health check
        self._wait_healthy()

    def _wait_healthy(self, timeout: float = 10.0):
        """Poll the health endpoint until the server is ready."""
        deadline = time.monotonic() + timeout
        last_err = None

        while time.monotonic() < deadline:
            # Check if process died
            if self._process and self._process.poll() is not None:
                stderr = self._process.stderr.read().decode() if self._process.stderr else ""
                raise RuntimeError(
                    f"Stitch server exited with code {self._process.returncode}.\n{stderr}"
                )

            try:
                resp = httpx.get(f"{self.url}/v1/health", timeout=1.0)
                if resp.status_code == 200:
                    logger.info("embedded server ready on port %d", self._port)
                    return
            except Exception as e:
                last_err = e

            time.sleep(0.1)

        self.stop()
        raise TimeoutError(
            f"Stitch server failed to start within {timeout}s. Last error: {last_err}"
        )

    def stop(self):
        """Stop the embedded server and clean up."""
        if self._process is None:
            return

        proc = self._process
        self._process = None

        if proc.poll() is None:
            logger.info("stopping embedded server (pid=%d)", proc.pid)
            proc.terminate()
            try:
                proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                logger.warning("force-killing embedded server")
                proc.kill()
                proc.wait()

        # Clean up the temporary database
        for suffix in ("", "-wal", "-shm"):
            path = self._db_path + suffix
            try:
                os.unlink(path)
            except FileNotFoundError:
                pass

    def __del__(self):
        self.stop()

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.stop()
