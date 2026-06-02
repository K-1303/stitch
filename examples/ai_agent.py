"""
AI Content Pipeline — Real LLM calls orchestrated by Stitch.

Uses Groq API (free tier) to run a 3-step content pipeline:

  1. research_topic  → gather key points about a topic
  2. write_draft     → write a short blog post (runs after research)
  3. review_content  → polish and improve the draft (runs after writing)

Each step makes a real LLM call. Stitch handles the execution order,
retries on failure, and state tracking automatically.

Setup:
  pip install stitch-eng-sdk groq

  # Get a free API key from https://console.groq.com/keys
  export GROQ_API_KEY="your_key_here"

Usage:
  python examples/ai_agent.py
"""

import os
import sys
import threading
import textwrap
import stitch

# ── Pretty terminal output ──

class C:
    BOLD    = "\033[1m"
    DIM     = "\033[2m"
    CYAN    = "\033[96m"
    GREEN   = "\033[92m"
    YELLOW  = "\033[93m"
    MAGENTA = "\033[95m"
    BLUE    = "\033[94m"
    RESET   = "\033[0m"


def header(text):
    w = 60
    print(f"\n{C.CYAN}{'━' * w}")
    print(f"  {C.BOLD}{text}{C.RESET}")
    print(f"{C.CYAN}{'━' * w}{C.RESET}\n")


def step(emoji, label, detail=""):
    print(f"  {emoji}  {C.BOLD}{label}{C.RESET}", end="")
    if detail:
        print(f"  {C.DIM}{detail}{C.RESET}")
    else:
        print()


def box(title, content, color=C.GREEN):
    border = "─" * 56
    print(f"\n  {color}┌{border}┐{C.RESET}")
    print(f"  {color}│{C.RESET} {C.BOLD}{title}{C.RESET}")
    print(f"  {color}├{border}┤{C.RESET}")
    for line in content.strip().split("\n"):
        for wl in textwrap.fill(line.strip(), width=54).split("\n"):
            print(f"  {color}│{C.RESET} {wl}")
    print(f"  {color}└{border}┘{C.RESET}\n")


# ── Groq ──

def ask_llm(prompt: str) -> str:
    import random
    from groq import Groq

    # ~30% chance of a simulated transient failure
    # if random.random() < 0.3:
    #     raise RuntimeError("🔥 Random transient failure — Stitch will retry!")

    api_key = os.getenv("GROQ_API_KEY")
    if not api_key:
        print(f"\n  {C.YELLOW}⚠  Set GROQ_API_KEY first{C.RESET}")
        print(f"  {C.DIM}Free key → https://console.groq.com/keys{C.RESET}\n")
        sys.exit(1)

    client = Groq(api_key=api_key)
    resp = client.chat.completions.create(
        messages=[{"role": "user", "content": prompt}],
        model="llama-3.1-8b-instant",
        max_tokens=512,
        temperature=0.7,
    )
    return resp.choices[0].message.content


# ── Tasks ──

@stitch.task(max_attempts=3)
def research_topic(topic):
    step("🔍", "Researching", topic)
    result = ask_llm(
        f"Research this topic and list 4-5 key bullet points "
        f"with interesting facts. Keep it under 150 words.\n\nTopic: {topic}"
    )
    box("Research Notes", result, C.CYAN)
    return {"research": result}


@stitch.task(max_attempts=3)
def write_draft(topic, _dep=None):
    step("✍️ ", "Writing draft")
    result = ask_llm(
        f"Write a short, engaging blog post (under 200 words) about this topic. "
        f"Use a conversational tone with a catchy opening.\n\nTopic: {topic}"
    )
    box("Draft", result, C.MAGENTA)
    return {"draft": result}


@stitch.task(max_attempts=3)
def review_content(topic, _dep=None):
    step("🔎", "Reviewing & polishing")
    result = ask_llm(
        f"Write the final, polished version of a blog post about this topic. "
        f"Make it tight, engaging, and under 200 words.\n\nTopic: {topic}"
    )
    box("Final Article", result, C.GREEN)
    return {"final": result}


# ── Workflow ──

@stitch.workflow
def ai_content_pipeline(inp):
    t = inp["topic"]

    research = research_topic(topic=t)
    draft = write_draft(topic=t, _dep=research)
    review_content(topic=t, _dep=draft)


# ── Main ──

if __name__ == "__main__":
    topic = "Why workflow engines are the backbone of modern AI agents"

    header("🤖  Stitch × Gemini — AI Content Pipeline")
    step("📝", "Topic:", topic)

    API_KEY = os.environ.get(
        "STITCH_API_KEY",
        "sk_69e10812022d8cb889d9d91ecfa770e7af93c91fa956fe1a380b3d26f75e6993",
    )
    client = stitch.Client(api_key=API_KEY)
    step("☁️ ", "Connected to Stitch Cloud")

    worker = stitch.Worker(client, tasks=[research_topic, write_draft, review_content])
    threading.Thread(target=worker.start, daemon=True).start()
    step("👷", "Worker ready")
    print()

    run = client.run(ai_content_pipeline, input={"topic": topic})
    step("🚀", "Workflow submitted", run.id)
    print(f"\n  {C.DIM}Running pipeline...{C.RESET}\n")

    try:
        result = run.wait(timeout=180)
        header(f"✅  Done — {result.status.value}")
    except RuntimeError as e:
        header("❌  Failed")
        print(f"  {C.YELLOW}{e}{C.RESET}")
    except TimeoutError:
        header("⏰  Timed Out")
    finally:
        worker.stop()
        client.close()
