---
title: "Node bootstrap scripts"
description: "Save a script once and run it on the first boot of every cloud server Levelrail creates for you."
"og:url": "https://docs.levelrail.com/node-bootstrap-scripts"
---

A bootstrap script runs once on a new cloud node's first boot, after the built-in bootstrap. Use it to install your monitoring agent, add users or set kernel options.

## Save a script

```bash
levelrail-cli bootstrap-script create --name hardening --file ./harden.sh
levelrail-cli bootstrap-script list
levelrail-cli bootstrap-script show <id>
levelrail-cli bootstrap-script delete <id>
```

Then pick the script in the **Add node** wizard when you [provision a cloud server](/node-provisioning), or send its id as `bootstrap_script_id`.

## Rules

- The control plane stores the script as text and never runs it itself.
- Do not put secrets in a script.
- Creating, reading, changing and deleting script bodies needs a root token.
- Defaults are 64 KiB per script and 50 scripts. Change them with `APP_BOOTSTRAP_SCRIPT_MAX_BYTES` and `APP_BOOTSTRAP_SCRIPT_MAX_COUNT`.
