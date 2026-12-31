# Levelrail Python SDK

Python SDK for Levelrail, an open source self-hosted PaaS: deploy and manage apps on your own servers through the control plane API. Levelrail is a Vercel, Heroku and Coolify alternative with git push deploys, preview environments, rollbacks, free HTTPS and managed databases.

[Docs](https://docs.levelrail.com) &middot; [GitHub](https://github.com/glincker/levelrail) &middot; [Live demo](https://demo.levelrail.com) &middot; [API reference](https://docs.levelrail.com/api-reference)

```sh
pip install "git+https://github.com/glincker/levelrail#subdirectory=sdk/python"
```

A small client for the Levelrail control plane API. Standard library only, Python 3.9 or newer.
The package name `levelrail-sdk` is a placeholder and the package is not published. Licensing is pending.

```python
from levelrail import Client

c = Client("https://control.example.com", token)
for app in c.all_apps(limit=50):
    print(app["name"])
c.set_env("web", {"MODE": "prod"})
for ev in c.changes():
    print(ev)
```

The operation table in `levelrail/_operations.py` is generated from `docs/public/openapi.json`
(`go run ./scripts/gen-python-sdk`). Any operation is reachable with `Client.invoke(operation_id, ...)`.
Tokens and environment values never appear in reprs or exceptions.

Admin helpers cover pending changes (`get_pending_changes`, `list_pending_changes`, `apply_pending_changes`), alert rule copy (`copy_alert_rules`), backup target moves (`plan_backup_target_move`, `move_backup_target`) and server OS updates (`get_node_os_updates`, `set_node_os_updates`, `get_node_patch_batch`, `start_node_patch_batch`, `stop_node_patch_batch`).

Tests: `python3 -m unittest discover -s sdk/python/tests` from the repository root.
