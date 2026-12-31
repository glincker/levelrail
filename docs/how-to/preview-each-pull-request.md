---
title: "How to preview each pull request"
sidebarTitle: "Preview each pull request"
description: "Turn on previews for an app built from Git, open the preview URL for a pull request, and clean it up when the pull request closes."
---

After this guide every pull request to your app's repository gets its own running preview. You find its URL, and you know when it is removed.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Connect the repository">
The app must deploy from Git. Follow [Deploy from Git](/how-to/deploy-from-git) first, so pull request events reach Levelrail.
</Step>
<Step title="Turn on previews">
Open the app's **Previews** page and turn previews on. Previews are password protected by default. Choose **Reveal** to see the gate password, or leave it on and share it with reviewers.
</Step>
<Step title="Open the preview">
Open a pull request. Its preview appears on the app's **Previews** page with its URL. Open it from there.
</Step>
<Step title="Clean up">
Closing or merging the pull request tears its preview down, whether or not it merged. Teardown also removes the preview's containers and its env overrides.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli apps previews enable web
levelrail-cli apps previews list web
levelrail-cli apps previews open web 42
levelrail-cli apps previews teardown web 42
levelrail-cli apps previews disable web
```

`apps previews enable` turns previews on for the app. `apps previews list` shows each preview and its URL. `apps previews open` opens one in your browser, or use `--print` to print the URL instead. `apps previews teardown` removes one preview now, and `apps previews disable` stops new previews.
</Tab>
</Tabs>

## Check it worked

Run `levelrail-cli apps previews list web` after you open a pull request. The new preview is listed with a URL, and opening it shows your change running. After the pull request closes, the same list no longer shows it.

## Frequently asked questions

### Why does the preview ask for a password?

Previews are gated by default. The user name is `preview`. To share a preview openly, run `levelrail-cli apps previews settings web --gate=false`, but only do this when the app holds no real data.

### A preview was not removed. Why?

A preview with no updates is removed after its time to live, 7 days by default. Set it per app with `--ttl-hours` on `apps previews settings`, or remove it now with `apps previews teardown`.

### Do pushes to the pull request redeploy the preview?

Yes. A new commit redeploys it. An edit with no new commit, such as a title change, leaves the running preview alone.

## Related

- [Deploy from Git](/how-to/deploy-from-git)
- [Set environment variables and secrets](/how-to/set-environment-variables-and-secrets)
- [Previews](/previews)
