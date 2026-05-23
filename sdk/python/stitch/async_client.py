import asyncio
import time
from typing import Any
import httpx
from .client import Workflow, WorkflowRun, _is_recording

class AsyncWorkflowRun:
    def __init__(self, client: "AsyncClient", wf_id: str):
        self._client = client
        self.id = wf_id

    async def status(self) -> Workflow:
        return await self._client.get_workflow(self.id)

    async def wait(self, timeout: float = 300, poll: float = 1.0) -> Workflow:
        deadline = time.monotonic() + timeout
        while True:
            wf = await self.status()
            if wf.status in ("completed", "failed"):
                if wf.status == "failed":
                    raise RuntimeError(f"Workflow {self.id} failed: {wf.error}")
                return wf
            if time.monotonic() >= deadline:
                raise TimeoutError(f"Workflow {self.id} still {wf.status} after {timeout}s")
            await asyncio.sleep(poll)

class AsyncClient:
    def __init__(self, base_url: str | None = None, api_key: str | None = None):
        headers = {}
        if api_key:
            headers["Authorization"] = f"Bearer {api_key}"
        if not base_url:
            raise ValueError("base_url is required for AsyncClient (embedded mode not supported async)")
            
        self._http = httpx.AsyncClient(
            base_url=base_url.rstrip("/"), timeout=30, headers=headers,
        )

    async def aclose(self):
        await self._http.aclose()

    async def __aenter__(self):
        return self

    async def __aexit__(self, *_):
        await self.aclose()

    async def create_workflow(self, name: str, input: Any = None, tasks: list[dict] | None = None, timeout_sec: int = 0) -> Workflow:
        body = {"name": name, "input": input or {}, "tasks": tasks or []}
        if timeout_sec > 0:
            body["timeout_sec"] = timeout_sec
        resp = await self._http.post("/v1/workflows", json=body)
        resp.raise_for_status()
        return Workflow._from(resp.json())

    async def get_workflow(self, wf_id: str) -> Workflow:
        resp = await self._http.get(f"/v1/workflows/{wf_id}")
        if resp.status_code == 404:
            raise KeyError(f"Workflow not found: {wf_id}")
        resp.raise_for_status()
        return Workflow._from(resp.json())

    async def run(self, name_or_fn, input: Any = None, tasks: list[dict] | None = None, timeout_sec: int = 0) -> AsyncWorkflowRun:
        if callable(name_or_fn) and getattr(name_or_fn, "_stitch_workflow", False):
            name = name_or_fn._stitch_name
            tasks = name_or_fn._collect_tasks(input)
        else:
            name = name_or_fn
        wf = await self.create_workflow(name, input, tasks, timeout_sec=timeout_sec)
        return AsyncWorkflowRun(self, wf.id)
