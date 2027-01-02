"""Hand-written client core. Standard library only, Python 3.9 compatible."""
from __future__ import annotations

import email.utils
import http.client
import json
import time
import urllib.error
import urllib.parse
import urllib.request
from typing import Any, Dict, Iterator, List, Mapping, Optional, Sequence, Tuple

from ._operations import OPERATIONS

NEXT_CURSOR_HEADER = "X-Next-Cursor"
# Longer than the server's largest stream heartbeat (5 minutes).
STREAM_MIN_TIMEOUT = 360.0
# Answers a restarting server or proxy gives.
TRANSIENT_STATUSES = (429, 502, 503, 504)
RETRY_BASE = 0.25
RETRY_MAX = 30.0

Object = Dict[str, Any]


class LevelrailError(Exception):
    """Base class for SDK errors."""


class APIError(LevelrailError):
    """A non-2xx response. The message never echoes request bodies."""

    def __init__(self, status: int, message: str, code: str = "", fix: Optional[Dict[str, Any]] = None, request_id: str = "", retry_after: Optional[float] = None) -> None:
        super().__init__("levelrail: HTTP %d: %s" % (status, message))
        self.status = status
        self.message = message
        self.code = code
        self.fix = fix
        self.request_id = request_id
        self.retry_after = retry_after


class NetworkError(LevelrailError):
    """The request never got a full answer."""


def is_transient(err: BaseException) -> bool:
    if isinstance(err, APIError):
        return err.status in TRANSIENT_STATUSES
    return isinstance(err, NetworkError)


def build_path(template: str, params: Sequence[str]) -> str:
    """Fill {placeholders} in order with percent-escaped params."""
    out: List[str] = []
    used = 0
    rest = template
    while True:
        start = rest.find("{")
        if start < 0:
            out.append(rest)
            break
        end = rest.find("}", start)
        if end < 0 or used >= len(params):
            raise LevelrailError("levelrail: path %r needs more parameters" % template)
        out.append(rest[:start])
        out.append(urllib.parse.quote(params[used], safe=""))
        used += 1
        rest = rest[end + 1:]
    if used != len(params):
        raise LevelrailError(
            "levelrail: path %r takes %d parameters, got %d" % (template, used, len(params))
        )
    return "".join(out)


class Client:
    """Talks to one control plane with a bearer API token."""

    def __init__(self, base_url: str, token: str, timeout: Optional[float] = 30.0, max_retries: int = 2) -> None:
        self._base_url = base_url.rstrip("/")
        self._token = token
        self.timeout = timeout
        # Only GET is retried, never a write.
        self.max_retries = max_retries

    def __repr__(self) -> str:
        # The token is never part of the repr.
        return "Client(base_url=%r)" % self._base_url

    def _open(
        self,
        op_id: str,
        params: Sequence[str],
        query: Optional[Mapping[str, str]],
        body: Optional[Any],
        accept: str,
        idempotency_key: Optional[str],
        timeout: Optional[float],
    ) -> Any:
        op = OPERATIONS.get(op_id)
        if op is None:
            raise LevelrailError("levelrail: unknown operation %r" % op_id)
        url = self._base_url + build_path(op.path, params)
        if query:
            url += "?" + urllib.parse.urlencode(query)
        data = None
        headers = {"Authorization": "Bearer " + self._token, "Accept": accept}
        if body is not None:
            data = json.dumps(body).encode("utf-8")
            headers["Content-Type"] = "application/json"
        if idempotency_key:
            headers["Idempotency-Key"] = idempotency_key
        req = urllib.request.Request(url, data=data, headers=headers, method=op.method)
        attempt = 0
        while True:
            try:
                return urllib.request.urlopen(req, timeout=timeout)  # noqa: S310
            except urllib.error.HTTPError as err:
                failure: LevelrailError = _api_error(err)
            except (OSError, http.client.HTTPException) as err:
                # Only the reason is kept, never the request.
                failure = NetworkError("levelrail: request failed: %s" % (getattr(err, "reason", err),))
            wait = getattr(failure, "retry_after", None)
            if wait is None:
                wait = RETRY_BASE * (2 ** attempt)
            if (
                op.method != "GET"
                or attempt >= self.max_retries
                or wait > RETRY_MAX
                or not is_transient(failure)
            ):
                raise failure from None
            time.sleep(wait)
            attempt += 1

    def invoke(
        self,
        op_id: str,
        params: Sequence[str] = (),
        query: Optional[Mapping[str, str]] = None,
        body: Optional[Any] = None,
        idempotency_key: Optional[str] = None,
    ) -> Tuple[Any, Mapping[str, str]]:
        """Call any operation by id. Returns the decoded JSON and the response headers."""
        resp = self._open(
            op_id, params, query, body, "application/json", idempotency_key, self.timeout
        )
        with resp:
            try:
                raw = resp.read()
            except (OSError, http.client.HTTPException) as err:
                raise NetworkError("levelrail: read response failed: %s" % (err,)) from None
            headers = dict(resp.headers.items())
        if not raw.strip():
            return None, headers
        try:
            return json.loads(raw), headers
        except ValueError:
            raise LevelrailError("levelrail: decode response failed") from None

    def open_stream(self, op_id: str, params: Sequence[str] = ()) -> Any:
        """Open a text/event-stream response. The caller closes it."""
        timeout = None if self.timeout is None else max(self.timeout, STREAM_MIN_TIMEOUT)
        return self._open(op_id, params, None, None, "text/event-stream", None, timeout)

    def list_apps(
        self, limit: int = 0, cursor: str = "", query: str = ""
    ) -> Tuple[List[Object], str]:
        """One page of apps and the next cursor ('' at the end)."""
        q: Dict[str, str] = {}
        if limit > 0:
            q["limit"] = str(limit)
        if cursor:
            q["cursor"] = cursor
        if query:
            q["q"] = query
        data, headers = self.invoke("handleListApps", query=q)
        return data or [], _header(headers, NEXT_CURSOR_HEADER)

    def get_app(self, name: str) -> Object:
        data, _ = self.invoke("handleGetApp", [name])
        return data

    def create_app(self, body: Object, idempotency_key: Optional[str] = None) -> Object:
        data, _ = self.invoke("handleCreateApp", body=body, idempotency_key=idempotency_key)
        return data

    def deploy_app(
        self, name: str, body: Optional[Object] = None, idempotency_key: Optional[str] = None
    ) -> Object:
        """Deploy an image. body needs "image" or "release_id"."""
        if not body or not (body.get("image") or body.get("release_id")):
            raise LevelrailError('levelrail: deploy_app needs body={"image": ...} or a release_id')
        data, _ = self.invoke(
            "handleTriggerDeploy", [name], body=body, idempotency_key=idempotency_key
        )
        return data

    def rollback_app(self, name: str, deploy_id: str) -> Object:
        data, _ = self.invoke("handleRollbackToDeploy", [name, deploy_id], body={})
        return data

    def list_deploys(self, name: str) -> List[Object]:
        """The newest page of deploy attempts. Each id works with rollback_app."""
        data, _ = self.invoke("handleListDeployAttempts", [name])
        return data or []

    def get_env(self, name: str) -> List[Object]:
        """Variables bound to an app. The server masks secret values."""
        data, _ = self.invoke("handleListBoundEnv", [name])
        return data or []

    def set_env(self, name: str, variables: Mapping[str, str]) -> Object:
        """Replace the plain environment of an app. Values are never put into errors."""
        data, _ = self.invoke("handleUpdateApp", [name], body={"env": dict(variables)})
        return data

    def health(self) -> Object:
        data, _ = self.invoke("handleHealthz")
        return data

    def copy_alert_rules(self, name: str, targets: Sequence[str], dry_run: bool = False) -> Object:
        """Copy an app's alert rules to other apps. dry_run only reports."""
        body = {"targets": list(targets), "dry_run": dry_run}
        data, _ = self.invoke("handleCopyAlertRules", [name], body=body)
        return data

    def get_pending_changes(self, name: str) -> Object:
        """Saved changes of an app that wait for a restart."""
        data, _ = self.invoke("handlePendingChanges", [name])
        return data

    def list_pending_changes(self) -> Object:
        """Under "apps", every app the token can deploy that waits for a restart."""
        data, _ = self.invoke("handleFleetPendingChanges")
        return data

    def apply_pending_changes(self, name: str) -> Object:
        """Restart an app so it picks up its saved changes. A no-op when none wait."""
        data, _ = self.invoke("handleApplyPending", [name], body={})
        return data

    def plan_backup_target_move(self, from_id: str, to_id: str) -> Object:
        """Preview moving every app backup. The result carries plan_hash."""
        body = {"to": to_id, "dry_run": True}
        data, _ = self.invoke("handleMoveBackupTarget", [from_id], body=body)
        return data

    def move_backup_target(self, from_id: str, to_id: str, plan_hash: str) -> Object:
        """Apply a previewed move. The server rejects a stale plan_hash."""
        body = {"to": to_id, "plan_hash": plan_hash}
        data, _ = self.invoke("handleMoveBackupTarget", [from_id], body=body)
        return data

    def get_node_patch_batch(self) -> Object:
        """The running or last multi server update, under "batch"."""
        data, _ = self.invoke("handleGetNodePatchBatch")
        return data

    def start_node_patch_batch(self, servers: Sequence[Mapping[str, str]]) -> Object:
        """Install OS updates one server at a time. Each entry has node_id and preview_id.

        The confirmation is sent, so calling this starts the run.
        """
        body = {"servers": [dict(s) for s in servers], "confirm": True}
        data, _ = self.invoke("handleStartNodePatchBatch", body=body)
        return data

    def stop_node_patch_batch(self) -> Object:
        """The running server finishes, the rest do not start."""
        data, _ = self.invoke("handleStopNodePatchBatch", body={})
        return data

    def get_node_os_updates(self, node_id: str) -> Object:
        data, _ = self.invoke("handleGetNodeOSUpdates", [node_id])
        return data

    def set_node_os_updates(self, node_id: str, enabled: bool) -> Object:
        data, _ = self.invoke("handleSetNodeOSUpdates", [node_id], body={"enabled": enabled})
        return data

    def all_apps(self, limit: int = 0, query: str = "") -> Iterator[Object]:
        """Iterate every app, following X-Next-Cursor page by page."""
        from .pagination import paginate

        return paginate(lambda cursor: self.list_apps(limit, cursor, query))

    def wait_for_deploy(
        self, name: str, deploy_id: str = "latest", timeout: float = 600.0, interval: float = 2.0
    ) -> Object:
        """Block until a deploy is healthy. See deploys.wait_for_deploy."""
        from .deploys import wait_for_deploy

        return wait_for_deploy(self, name, deploy_id, timeout, interval)

    def follow_deploy_log(
        self, name: str, deploy_id: str = "latest", interval: float = 2.0, quiet: float = 2.0
    ) -> Iterator[Object]:
        """Yield deploy log entries. See deploys.follow_deploy_log."""
        from .deploys import follow_deploy_log

        return follow_deploy_log(self, name, deploy_id, interval, quiet)

    def changes(self) -> Iterator[Object]:
        """Stream events/changes. See pagination.changes for the event shape."""
        from .pagination import changes

        return changes(self)


def _header(headers: Mapping[str, str], name: str) -> str:
    lower = name.lower()
    for k, v in headers.items():
        if k.lower() == lower:
            return v
    return ""


def _retry_after(value: Optional[str]) -> Optional[float]:
    """Retry-After is either delta seconds or an HTTP date."""
    if not value:
        return None
    try:
        return max(0.0, float(value))
    except ValueError:
        pass
    try:
        return max(0.0, email.utils.parsedate_to_datetime(value).timestamp() - time.time())
    except (TypeError, ValueError):
        return None


def _api_error(err: urllib.error.HTTPError) -> APIError:
    try:
        raw = err.read(1 << 16).decode("utf-8", "replace").strip()
    except Exception:  # noqa: BLE001 - body is best effort
        raw = ""
    finally:
        err.close()
    msg = raw
    code, fix, request_id = "", None, ""
    try:
        parsed = json.loads(raw)
        if isinstance(parsed, dict):
            if isinstance(parsed.get("error"), str) and parsed["error"]:
                msg = parsed["error"]
            if isinstance(parsed.get("code"), str):
                code = parsed["code"]
            if isinstance(parsed.get("fix"), dict):
                fix = parsed["fix"]
            if isinstance(parsed.get("request_id"), str):
                request_id = parsed["request_id"]
    except ValueError:
        pass
    return APIError(err.code, msg or (err.reason if isinstance(err.reason, str) else "") or "error", code, fix, request_id, _retry_after(err.headers.get("Retry-After") if err.headers else None))
