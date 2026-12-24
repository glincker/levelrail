---
title: "Server links"
description: "Link two Levelrail servers and let one read the status of selected projects on the other (beta)."
"og:url": "https://docs.levelrail.com/server-links"
---

A server link connects two separate Levelrail servers so one can read the status of projects you select on the other. It is in beta and off by default. A new link shares nothing until you pick a project.

## Before you start

- Both servers run Linux and have the decision engine. Without it, the page says linking is unavailable and why.
- Both servers have a master key configured.
- The server that creates the invitation must be reachable from the other one on the address and port you enter. The dashboard suggests port 7443.
- You need root access. Creating, accepting and confirming a link, changing access and resuming ask you to confirm your password.

Turn linking on, on both servers:

```bash
levelrail-cli settings runtime set linking.enabled true --confirm-weakening
```

## Link two servers

<Tabs>
<Tab title="Dashboard">

1. On the first server, open **Servers**, then the **Server links** tab, choose **Create invitation**, and enter the address the other server uses to reach this one. Copy the code: it is shown only once.
2. On the second server, choose **Accept invitation** and paste the code.
3. On both servers, compare the pairing phrase. If the words match, pick the projects the other server can see and confirm. If they differ, revoke the link.

</Tab>
<Tab title="CLI">

```bash
# first server
levelrail-cli server-links invite --name office --address home.example.com:7443
# second server: asks for the invitation
levelrail-cli server-links accept --name home
# both servers: show the phrase, then confirm with the phrase the OTHER server shows
levelrail-cli server-links phrase <link id>
levelrail-cli server-links confirm <link id> --status <project id>
```

</Tab>
</Tabs>

An invitation expires after 10 minutes by default (`APP_LINK_INVITE_TTL`, at most 15 minutes).

## What the other server sees

For each project you select: the app names, their health, image tag, last deploy result and time, and your Levelrail version. Read what a linked server shares with you with:

```bash
levelrail-cli server-links status <link id>
```

Treat the answer as information from the other server, not as proof.

## Change or end a link

```bash
levelrail-cli server-links list
levelrail-cli server-links grants <link id> --status <project id>
levelrail-cli server-links grants <link id> --none
levelrail-cli server-links suspend <link id>
levelrail-cli server-links resume <link id>
levelrail-cli server-links revoke <link id>
```

`grants` replaces all access, so pass every project you want to keep. `suspend` stops a link until you resume it. `revoke` ends it for good. `levelrail-cli security lock` stops every link at once.

A linked server cannot deploy apps on the other one. The CLI refuses `--deploy`.

The API is under `/api/v1/server-links`.
