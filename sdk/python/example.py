"""
E2E example: 3-step order processing with retries.

Run:
  Terminal 1:  cd ~/Codes/stitch && ./stitch
  Terminal 2:  cd ~/Codes/stitch/sdk/python && python example.py
"""

import sys, threading, time, random
sys.path.insert(0, ".")
import stitch

# ── Tasks ──

@stitch.task
def charge_payment(order_id, amount, card_last4):
    print(f"  💳 Charging ₹{amount} to card ending {card_last4}")
    time.sleep(0.2)
    txn = f"txn_{random.randint(100000, 999999)}"
    print(f"     ✓ Payment {txn}")
    return {"transaction_id": txn}

@stitch.task
def create_shipment(order_id, address):
    print(f"  📦 Creating shipment to {address}...")
    if random.random() < 0.5:
        raise ConnectionError("Carrier API timed out!")  # Stitch retries this
    tracking = f"1Z{random.randint(10**9, 10**10 - 1)}"
    print(f"     ✓ Tracking: {tracking}")
    return {"tracking": tracking}

@stitch.task
def send_email(email, order_id):
    print(f"  ✉️  Emailing {email}: Your order {order_id} is on the way!")
    return {"sent": True}

# ── Workflow ──

@stitch.workflow
def process_order(inp):
    charge_payment(order_id=inp["order_id"], amount=inp["amount"], card_last4=inp["card"])
    create_shipment(order_id=inp["order_id"], address=inp["address"])
    send_email(email=inp["email"], order_id=inp["order_id"])

# ── Main ──

if __name__ == "__main__":
    client = stitch.Client("http://localhost:8080")

    worker = stitch.Worker(client, tasks=[charge_payment, create_shipment, send_email])
    threading.Thread(target=worker.start, daemon=True).start()

    order = {
        "order_id": "ORD-001",
        "email": "user@example.com",
        "amount": 4999,
        "card": "4242",
        "address": "123 MG Road, Bangalore",
    }

    print(f"\n{'='*50}")
    print(f"📦 Submitting: {order['order_id']}")
    print(f"{'='*50}\n")

    run = client.run(process_order, input=order)
    print(f"🆔 Workflow: {run.id}\n")

    try:
        result = run.wait(timeout=90)
        print(f"\n✅ Done! Status: {result.status}")
    except RuntimeError as e:
        print(f"\n❌ Failed after all retries: {e}")
    except TimeoutError:
        print(f"\n⏰ Timed out")
    finally:
        worker.stop()
        client.close()
