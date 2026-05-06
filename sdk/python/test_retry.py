"""End-to-end test: task fails twice, then succeeds on attempt 3.
Verifies error propagation: task raises → worker reports fail → engine retries."""

import sys, time, threading
sys.path.insert(0, ".")

import stitch

# Track how many times the task has been called
call_count = 0

@stitch.task
def flaky_task(msg: str):
    global call_count
    call_count += 1
    if call_count <= 2:
        raise ValueError(f"simulated failure #{call_count}")
    return {"result": f"success on attempt {call_count}", "msg": msg}

@stitch.task
def stable_task(x: str):
    return {"echo": x}

# Start worker in background thread
client = stitch.Client("http://localhost:8080")
worker = stitch.Worker(client, tasks=[flaky_task, stable_task])
worker_thread = threading.Thread(target=worker.start, kwargs={"poll_timeout": 5}, daemon=True)
worker_thread.start()

# Create workflow with both tasks
wf = client.create_workflow(
    name="retry_test",
    input={"test": True},
    tasks=[
        {"name": "flaky_task", "input": {"msg": "hello"}},
        {"name": "stable_task", "input": {"x": "world"}},
    ],
)
print(f"Created workflow: {wf.id} (status={wf.status})")

# Poll until done (give it time for retries — 5s + 30s backoff)
print("Waiting for workflow to complete (retries have backoff)...")
deadline = time.monotonic() + 90  # generous timeout for backoff delays
while True:
    wf = client.get_workflow(wf.id)
    print(f"  status={wf.status}")
    if wf.status in ("completed", "failed"):
        break
    if time.monotonic() >= deadline:
        print("TIMEOUT")
        break
    time.sleep(3)

worker.stop()

print(f"\nFinal status: {wf.status}")
print(f"flaky_task called {call_count} times")

assert wf.status == "completed", f"Expected completed, got {wf.status}"
assert call_count == 3, f"Expected 3 calls, got {call_count}"
print("\n✓ Error propagation test passed")
