# Apps calling apps

When one app calls another, the address in its variable has to match what the
other app answers to. A wrong port, `localhost`, or a missing network rule shows
up in the logs as "connection refused" or "host not found".

## Find wrong addresses

```sh
levelrail-cli apps addresses            # every app you can see
levelrail-cli apps addresses web --check
```

The dashboard shows the same list in the **Connections** card on the project
page and in the app's **Environment** tab.

| Problem | Meaning |
| --- | --- |
| `loopback` | `localhost` inside a container is that container, not another app. |
| `wrong_port` | The target app is configured for a different port. |
| `not_connected` | No shared network or allow rule between the two apps. |
| `unknown_name` | No app the caller can reach answers to that name. |
| `browser_internal` | A browser variable (`NEXT_PUBLIC_*`, `VITE_*`) holds an internal name. |
| `other_server` | The apps run on different servers. |
| `target_stopped` | The target app is stopped. |
| `public_domain` | A hint: the public domain is used for an app next door. |

Only the variable name, host and port are shown. User, password, path and query
are never returned. Secret variables, and variables marked sensitive by you or by
their name, are not read. They show as "not checked".

Listing needs read access. `--check` connects from the calling container, so it
needs more: root, the same right as exec. A paired device or a normal token gets
`403`; leave out `--check`, or use a root token. Exec must be enabled for the app. An image without `nc` or `bash` shows
"not checked". One check has a time limit for all addresses together (setting
`network.address_check_budget`), and those not reached show "not checked" too.
Only findings a check has confirmed appear in the attention list,
and check results are kept until the control plane restarts.

## Fix

```sh
levelrail-cli apps addresses web --fix         # show the plan
levelrail-cli apps addresses web --fix --yes   # apply it
levelrail-cli apps addresses web --check --fix --yes   # check first, then fix
```

An app can listen on a port it does not declare. So a `loopback` address, or the
port of an app that is already connected, is changed only after a check failed.
That result counts for 5 minutes (setting `network.address_check_ttl`).
If a wrong port and a missing rule come together, the fix adds only the rule and
asks for a new check. No fix is offered when an app uses host networking.

The plan shows the old and new address and any allow rule. Applying it adds the
rule, rewrites the variable and restarts the app. Adding a rule needs root
that is not limited to one team or project:
without it the variable is left alone and the plan prints the command for an
admin. If the variables changed since the plan was shown, nothing is applied. If
the rule cannot be applied, it is removed and the variable stays as it was.
Another app may be the cause: see **Network > Private networks** or
`levelrail-cli private-networks map`, and the server log.

Values such as `NEXT_PUBLIC_*`, `VITE_*` and `REACT_APP_*` are built into the app.
The fix saves them and answers "rebuild required", since a restart does not apply
them. For `PUBLIC_*` and `NUXT_PUBLIC_*` it depends on the app, so the app restarts
and the answer is that a rebuild may be needed. In a protected
environment the fix does not change a variable: send the change through approval.

With several apps, one that cannot be changed (a locked app, for example) is
reported, the others are still fixed, and the command exits non-zero.

See also [private networks](private-networks.md).
