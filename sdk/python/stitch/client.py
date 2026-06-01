"""Stitch Python SDK — thin HTTP wrapper."""

from __future__ import annotations

# ── Stitch Cloud endpoint (baked into the SDK) ──────────────────────
STITCH_CLOUD_URL = "https://stitch-qalm.onrender.com"

import functools
import json
import logging
import signal
import threading
import time
from dataclasses import dataclass
from enum import Enum
from typing import Any

import httpx

from ._server import EmbeddedServer

logger = logging.getLogger("stitch")


class WorkflowStatus(str, Enum):
    PENDING = "pending"
    RUNNING = "running"
    COMPLETED = "completed"
    FAILED = "failed"


@dataclass
class Workflow:
    id: str
    name: str
    status: WorkflowStatus
    input: Any = None
    output: Any = None
    error: str | None = None

    @classmethod
    def _from(cls, d: dict) -> Workflow:
        return cls(
            id=d["id"], name=d["name"], status=WorkflowStatus(d["status"]),
            input=d.get("input"), output=d.get("output"),
            error=d.get("error") or None,
        )


class WorkflowRun:
    def __init__(self, client: Client, wf_id: str):
        self._client = client
        self.id = wf_id

    def status(self) -> Workflow:
        return self._client.get_workflow(self.id)

    def wait(self, timeout: float = 300, poll: float = 1.0) -> Workflow:
        deadline = time.monotonic() + timeout
        while True:
            wf = self.status()
            if wf.status in (WorkflowStatus.COMPLETED, WorkflowStatus.FAILED):
                if wf.status == WorkflowStatus.FAILED:
                    raise RuntimeError(f"Workflow {self.id} failed: {wf.error}")
                return wf
            if time.monotonic() >= deadline:
                raise TimeoutError(f"Workflow {self.id} still {wf.status} after {timeout}s")
            time.sleep(poll)


class Client:
    """Stitch workflow client.

    Modes
    -----
    **Cloud mode** — pass an ``api_key`` and the SDK connects to the
    hosted Stitch service automatically.  Users never need to know
    (or supply) the server URL.

    **Local mode** — omit ``api_key`` and an embedded Stitch server is
    started as a subprocess.  The server is stopped when :meth:`close`
    is called (or when the ``with`` block exits).

    Args:
        api_key: API key for Stitch Cloud.  When provided the SDK
            connects to the hosted service.  When ``None``, a local
            embedded server is started instead.
    """

    def __init__(self, api_key: str | None = None):
        self._server: EmbeddedServer | None = None
        headers = {}

        if api_key:
            # Cloud mode — connect to hosted Stitch.
            base_url = STITCH_CLOUD_URL
            headers["Authorization"] = f"Bearer {api_key}"
        else:
            # Local embedded mode — no auth needed.
            self._server = EmbeddedServer()
            base_url = self._server.url

        self._http = httpx.Client(
            base_url=base_url.rstrip("/"), timeout=30, headers=headers,
        )

    def close(self):
        self._http.close()
        if self._server is not None:
            self._server.stop()
            self._server = None

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.close()

    def create_workflow(self, name: str, input: Any = None, tasks: list[dict] | None = None, timeout_sec: int = 0) -> Workflow:
        body = {"name": name, "input": input or {}, "tasks": tasks or []}
        if timeout_sec > 0:
            body["timeout_sec"] = timeout_sec
        resp = self._http.post("/v1/workflows", json=body)
        resp.raise_for_status()
        return Workflow._from(resp.json())

    def get_workflow(self, wf_id: str) -> Workflow:
        resp = self._http.get(f"/v1/workflows/{wf_id}")
        if resp.status_code == 404:
            raise KeyError(f"Workflow not found: {wf_id}")
        resp.raise_for_status()
        return Workflow._from(resp.json())

    def run(self, name_or_fn, input: Any = None, tasks: list[dict] | None = None, timeout_sec: int = 0) -> WorkflowRun:
        if callable(name_or_fn) and getattr(name_or_fn, "_stitch_workflow", False):
            name = name_or_fn._stitch_name
            tasks = name_or_fn._collect_tasks(input)
        else:
            name = name_or_fn
        wf = self.create_workflow(name, input, tasks, timeout_sec=timeout_sec)
        return WorkflowRun(self, wf.id)


class TaskOutputRef:
    def __init__(self, task_name: str):
        self.task_name = task_name

_recording = threading.local()

def _is_recording():
    return getattr(_recording, "_tasks", None) is not None

def _extract_deps(inp, deps: set):
    if isinstance(inp, dict):
        for k, v in list(inp.items()):
            if isinstance(v, TaskOutputRef):
                deps.add(v.task_name)
                inp[k] = None
            else:
                _extract_deps(v, deps)
    elif isinstance(inp, list):
        for i, v in enumerate(inp):
            if isinstance(v, TaskOutputRef):
                deps.add(v.task_name)
                inp[i] = None
            else:
                _extract_deps(v, deps)

def task(max_attempts=None):
    def decorator(fn):
        @functools.wraps(fn)
        def wrapper(input_data=None, **kwargs):
            inp = kwargs or (input_data if isinstance(input_data, dict) else {})
            if isinstance(input_data, str):
                inp = json.loads(input_data)
            if _is_recording():
                deps = set()
                _extract_deps(inp, deps)
                t = {"name": fn.__name__, "input": inp}
                if deps:
                    t["depends_on"] = list(deps)
                if wrapper._stitch_max_attempts is not None:
                    t["max_attempts"] = wrapper._stitch_max_attempts
                _recording._tasks.append(t)
                return TaskOutputRef(fn.__name__)
            return fn(**inp)

        wrapper._stitch_task = True
        wrapper._stitch_name = fn.__name__
        wrapper._stitch_max_attempts = max_attempts
        return wrapper

    if callable(max_attempts):
        fn = max_attempts
        max_attempts = None
        return decorator(fn)
    return decorator


def workflow(fn):
    @functools.wraps(fn)
    def wrapper(input_data=None):
        return fn(input_data or {})

    def _collect_tasks(input_data=None):
        _recording._tasks = []
        try:
            fn(input_data or {})
            return list(_recording._tasks)
        finally:
            _recording._tasks = None

    wrapper._stitch_workflow = True
    wrapper._stitch_name = fn.__name__
    wrapper._collect_tasks = _collect_tasks
    return wrapper


class Worker:
    def __init__(self, client: Client, tasks: list):
        self._http = client._http
        self._handlers = {}
        for t in tasks:
            name = getattr(t, "_stitch_name", None) or t.__name__
            self._handlers[name] = t
        self._running = False

    def start(self, poll_timeout: int = 30):
        """Block and poll for tasks. Handles SIGINT/SIGTERM for graceful drain."""
        self._running = True
        is_main = threading.current_thread() is threading.main_thread()

        if is_main:
            prev_sigint = signal.getsignal(signal.SIGINT)
            prev_sigterm = signal.getsignal(signal.SIGTERM)

            def _shutdown(signum, frame):
                logger.info("shutdown signal received, draining")
                self._running = False

            signal.signal(signal.SIGINT, _shutdown)
            signal.signal(signal.SIGTERM, _shutdown)

        logger.info("worker started", extra={"handlers": list(self._handlers.keys())})

        try:
            while self._running:
                try:
                    resp = self._http.post("/v1/workers/poll", json={"timeout_sec": poll_timeout})
                    if resp.status_code == 204:
                        continue
                    if resp.status_code == 503:
                        logger.info("server shutting down, stopping worker")
                        break
                    resp.raise_for_status()
                    self._execute(resp.json())
                except Exception as e:
                    if not self._running:
                        break
                    logger.error("poll error: %s", e)
                    time.sleep(1)
        finally:
            if is_main:
                signal.signal(signal.SIGINT, prev_sigint)
                signal.signal(signal.SIGTERM, prev_sigterm)
            logger.info("worker stopped")

    def stop(self):
        self._running = False

    def _execute(self, task_data: dict):
        task_id = task_data["task_id"]
        name = task_data["name"]
        input_data = task_data.get("input", "{}")

        handler = self._handlers.get(name)
        if not handler:
            logger.error("no handler for task: %s", name)
            self._http.post(f"/v1/tasks/{task_id}/fail", json={"error": f"no handler for task: {name}"})
            return

        try:
            if isinstance(input_data, str):
                input_data = json.loads(input_data) if input_data else {}
            result = handler(input_data)
            output = result if result is not None else {}
            self._http.post(f"/v1/tasks/{task_id}/complete", json={"output": output})
            logger.info("task completed", extra={"task_id": task_id, "task_name": name})
        except Exception as e:
            self._http.post(f"/v1/tasks/{task_id}/fail", json={"error": str(e)})
            logger.warning("task failed", extra={"task_id": task_id, "task_name": name, "error": str(e)})
