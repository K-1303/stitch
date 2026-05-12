"""
AI Agent Example — LLM-powered content pipeline with rate-limit retries.

This example uses the installed stitch-sdk package (pip install stitch-sdk)
to orchestrate a 3-step AI content pipeline:

  1. research_topic  — gather information on a topic (LLM call)
  2. write_draft     — generate a blog post from the research (LLM call)
  3. review_content  — polish and fact-check the draft (LLM call)

Each LLM call has a ~40% chance of hitting a simulated 429 rate limit.
Stitch automatically retries failed tasks with backoff (5s → 30s → fail),
so the pipeline completes even when individual calls are flaky.

Usage:
  Terminal 1:  ./stitch server start
  Terminal 2:  .venv/bin/python examples/ai_agent.py
"""

import threading
import time
import random
import stitch


# ── Simulated LLM ──

def call_llm(prompt: str, fail_rate: float = 0.4) -> str:
    """Simulate an LLM API call with latency and rate-limit errors."""
    time.sleep(0.3 + random.random() * 0.2)
    if random.random() < fail_rate:
        raise Exception("429 Too Many Requests: rate limit exceeded")
    # Return a plausible stub response
    return f"[LLM response for: {prompt[:80]}]"


# ── Tasks ──

@stitch.task
def research_topic(topic):
    print(f"  🔍 Researching: {topic}")
    result = call_llm(f"Research the following topic thoroughly: {topic}")
    print(f"     ✓ Research complete")
    return {"research": result}

@stitch.task
def write_draft(topic, research):
    print(f"  ✍️  Writing draft about: {topic}")
    result = call_llm(f"Write a blog post about '{topic}' using this research: {research}")
    print(f"     ✓ Draft written")
    return {"draft": result}

@stitch.task
def review_content(draft):
    print(f"  🔎 Reviewing and polishing...")
    result = call_llm(f"Review, fact-check, and improve this draft: {draft}")
    print(f"     ✓ Review complete")
    return {"final_content": result}


# ── Workflow ──

@stitch.workflow
def ai_content_pipeline(inp):
    research_topic(topic=inp["topic"])
    write_draft(topic=inp["topic"], research="<from previous step>")
    review_content(draft="<from previous step>")


# ── Main ──

if __name__ == "__main__":
    client = stitch.Client("http://localhost:8080")

    all_tasks = [research_topic, write_draft, review_content]
    worker = stitch.Worker(client, tasks=all_tasks)
    threading.Thread(target=worker.start, daemon=True).start()

    topic = "How workflow engines handle fault tolerance"

    print(f"\n{'='*55}")
    print(f"  🤖 AI Content Pipeline")
    print(f"  Topic: {topic}")
    print(f"{'='*55}\n")

    run = client.run(ai_content_pipeline, input={"topic": topic})
    print(f"  🆔 Workflow: {run.id}\n")

    try:
        result = run.wait(timeout=120)
        print(f"\n  ✅ Pipeline complete! Status: {result.status}")
    except RuntimeError as e:
        print(f"\n  ❌ Failed after all retries: {e}")
    except TimeoutError:
        print(f"\n  ⏰ Timed out waiting for pipeline")
    finally:
        worker.stop()
        client.close()

    # Show the workflow in the CLI
    print(f"\n  💡 Run './stitch workflow get {run.id}' to inspect the result")
