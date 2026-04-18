class Client:
    # Talks to the Stitch REST API
    pass


class Worker:
    # Polls /v1/workers/poll and dispatches to registered task handlers
    pass


def task(fn):
    # Decorator — marks a function as a Stitch task
    return fn


def workflow(fn):
    # Decorator — marks a function as a Stitch workflow
    return fn
