"""Wait for a deploy and follow its log."""
from __future__ import annotations

import json
import queue
import socket
import threading
import time
from typing import Any, Dict, Iterator

from .client import LevelrailError, is_transient
from .pagination import read_sse

OUTCOME_IN_PROGRESS = "in_progress"
OUTCOME_HEALTHY = "healthy"
# How long a follow rides out failed reads in a row, in seconds.
FOLLOW_ERROR_GRACE = 120.0


class DeployError(Exception):
    """A deploy that finished without becoming healthy."""

    def __init__(self, app: str, deploy: Dict[str, Any]) -> None:
        self.app = app
        self.deploy = deploy
        self.outcome = str(deploy.get("outcome") or "")
        failure = deploy.get("failure") or {}
        self.code = str(failure.get("code") or "")
        self.reason = str(
            failure.get("cause") or deploy.get("outcome_reason") or deploy.get("error") or ""
        )
        msg = "levelrail: deploy %s of %r: %s" % (deploy.get("id"), app, self.outcome)
        super().__init__(msg + (": " + self.reason if self.reason else ""))


class DeployTimeoutError(Exception):
    """A deploy still unfinished when the wait gave up."""

    def __init__(self, app: str, deploy: Dict[str, Any], after: float) -> None:
        super().__init__(
            "levelrail: deploy %s of %r still unfinished after %gs" % (deploy.get("id"), app, after)
        )
        self.app = app
        self.deploy = deploy


def _done(deploy: Dict[str, Any]) -> bool:
    return deploy.get("outcome") not in (None, "", OUTCOME_IN_PROGRESS)


def _get(client: Any, app: str, deploy_id: str) -> Dict[str, Any]:
    data, _ = client.invoke("handleGetDeploy", [app, deploy_id or "latest"])
    return data or {}


def wait_for_deploy(
    client: Any, app: str, deploy_id: str = "latest", timeout: float = 600.0, interval: float = 2.0
) -> Dict[str, Any]:
    """Block until the deploy is healthy.

    Raises DeployError for any other final outcome and DeployTimeoutError after
    timeout seconds. "latest" is resolved once, so a newer deploy cannot take over.
    """
    deadline = time.monotonic() + timeout
    deploy: Dict[str, Any] = {"id": deploy_id}
    while True:
        delay = interval
        failure = None
        try:
            deploy = _get(client, app, deploy_id)
        except LevelrailError as err:
            if not is_transient(err):
                raise
            failure = err
            delay = max(interval, getattr(err, "retry_after", None) or 0.0)
        else:
            deploy_id = deploy.get("id") or deploy_id
            if _done(deploy):
                if deploy.get("outcome") != OUTCOME_HEALTHY:
                    raise DeployError(app, deploy)
                return deploy
        left = deadline - time.monotonic()
        if left <= 0:
            raise DeployTimeoutError(app, deploy, timeout) from failure
        time.sleep(min(delay, left))


def _interrupt(resp: Any) -> None:
    # Closing alone does not wake a thread blocked in recv.
    try:
        resp.fp.raw._sock.shutdown(socket.SHUT_RDWR)
    except (AttributeError, OSError):
        pass


def follow_deploy_log(
    client: Any, app: str, deploy_id: str = "latest", interval: float = 2.0, quiet: float = 2.0
) -> Iterator[Dict[str, Any]]:
    """Yield {"line", "stream"} entries until the deploy is finished and its log is quiet."""
    deploy = _get(client, app, deploy_id)
    deploy_id = deploy.get("id") or deploy_id
    resp = client.open_stream("handleDeployLogStream", [app, deploy_id])
    frames: "queue.Queue[Any]" = queue.Queue()
    end = object()

    def pump() -> None:
        try:
            for raw in read_sse(resp):
                frames.put(raw)
            frames.put(end)
        except Exception as err:  # noqa: BLE001 - handed to the consumer
            frames.put(err)

    reader = threading.Thread(target=pump, daemon=True)
    reader.start()
    try:
        done = _done(deploy)
        last_line = last_poll = time.monotonic()
        failing_since = None
        while True:
            try:
                item = frames.get(timeout=min(interval, quiet))
            except queue.Empty:
                item = None
            if item is end:
                return
            if isinstance(item, Exception):
                raise item
            if item is not None:
                last_line = time.monotonic()
                entry = _entry(item)
                if entry is not None:
                    yield entry
            now = time.monotonic()
            if done:
                if item is None and now - last_line >= quiet:
                    return
            elif now - last_poll >= interval:
                last_poll = now
                try:
                    done = _done(_get(client, app, deploy_id))
                    failing_since = None
                except LevelrailError as err:
                    failing_since = failing_since or now
                    if not is_transient(err) or now - failing_since > FOLLOW_ERROR_GRACE:
                        raise
                if done:
                    last_line = time.monotonic()
    finally:
        _interrupt(resp)
        reader.join(timeout=quiet)
        resp.close()


def _entry(raw: Dict[str, str]) -> Any:
    if raw["event"]:
        return None
    try:
        data = json.loads(raw["data"])
    except ValueError:
        return None
    return data if isinstance(data, dict) and "line" in data else None
