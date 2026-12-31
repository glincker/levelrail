---
title: "How to fix a failed deploy in Levelrail"
sidebarTitle: "Fix a failed deploy"
description: "Find out why a deploy failed, read the failure code and suggested fix, then retry it once the cause is gone."
---

After this guide you know why a deploy failed or did not become healthy, what to change, and whether running it again can work. Every failed or blocked deploy carries a `failure` object with a code, the failing step, a log excerpt and a suggested fix.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Open the failed deploy">
Open the app and go to **Deploys**. Select the row with the failed status.
</Step>
<Step title="Read the cause">
The deploy shows the failure code, the step that failed (for example building or starting), and the last log lines. Read the suggested fix first.
</Step>
<Step title="Fix the cause and deploy again">
Change what the fix names, such as an environment variable, the build path or the image tag. Start a new deploy from the app page. If the failure says it is retryable, a second try with no change can also work.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli apps deploys show web
levelrail-cli apps diagnose web
levelrail-cli apps deploys failed
```

`apps deploys show web` prints the failure of the latest deploy. Add a deploy id to read an older one, and `--json` for the raw object. `apps diagnose web` runs the same cause analysis for an app that is unhealthy now. `apps deploys failed` lists recent failed deploys across apps.
</Tab>
</Tabs>

## Read the failure code

| Field | Meaning |
| --- | --- |
| `code` | The failure class, such as `dockerfile_error`. `unknown` means no class matched; the log excerpt is still included. |
| `failing_step` | Where the deploy stopped, such as building. |
| `log_excerpt` | The last relevant log lines, with secrets removed. |
| `suggested_fix` | What to check or change first. |
| `retryable` | `true` when the same deploy can succeed without any change, such as after a temporary registry error. |

## Retry only when it makes sense

If `retryable` is `false`, change something before you deploy again. Retrying the same failing deploy only repeats the failure.

```bash
levelrail-cli apps deploys failed --retry --dry-run
levelrail-cli apps deploys failed --retry --yes
```

`--dry-run` shows which failed deploys a retry would run. Run the second command with `--yes` only when you are sure.

## Frequently asked questions

### The deploy failed but the old version still runs. Is the site down?

Not if the previous deploy is still healthy. A failed deploy does not replace a running app. Check the app page to be sure.

### The failure is `unknown`. What now?

Read the log excerpt, then run `levelrail-cli apps diagnose web`. If the cause is still unclear, the logs under [View logs](/view-logs) show the full output.

### Can I roll back instead?

Yes. If a healthy earlier deploy exists, see [Roll back a deploy](/roll-back-a-deploy).

## Related

- [Roll back a deploy](/roll-back-a-deploy)
- [View logs](/view-logs)
- [Set environment variables and secrets](/set-environment-variables-and-secrets)
