---
title: "Chat commands"
sidebarTitle: "Chat commands"
description: Ask for an app's status and latest deploys from Slack or Discord.
"og:url": "https://docs.levelrail.com/chat-commands"
---

Type `/levelrail status shop` in Slack or Discord to see how an app is doing, without signing in. Commands only read: they cannot deploy, restart or roll back.

## Set up

1. Turn on **Interactive approval buttons** for the Slack or Discord channel, as described in [Chat approvals](/chat-deploy-approvals). Commands use the same request URL and the same signing secret or public key.
2. Add the command on the platform:
   - **Slack:** in your Slack app, under **Slash Commands**, create `/levelrail` with the request URL `https://<your-levelrail-host>/api/v1/webhooks/slack/interactions`.
   - **Discord:** register a `levelrail` command once for your application, with your bot token:

     ```bash
     curl -X POST "https://discord.com/api/v10/applications/<application-id>/commands" \
       -H "Authorization: Bot <bot-token>" -H "Content-Type: application/json" \
       -d '{"name":"levelrail","description":"App status","options":[
         {"type":1,"name":"status","description":"Show status","options":[{"type":3,"name":"app","description":"App name"}]},
         {"type":1,"name":"deploys","description":"Latest deploys","options":[{"type":3,"name":"app","description":"App name","required":true}]},
         {"type":1,"name":"help","description":"Show commands"}]}'
     ```

3. Run `/levelrail help` in the conversation. It replies with the channel id and conversation id to use.
4. Allow apps for that conversation (needs a `root` token):

   ```bash
   levelrail-cli channels commands <channel-id> --conversation <conversation-id> --allow shop,blog
   ```

   The command shows the apps before and after, and prints a plan id. Run it again with `--confirm <plan-id>` to apply. Use `--remove` to take an app away.

## Commands

| Command | Reply |
| --- | --- |
| `status` | One line for each allowed app |
| `status <app>` | The app's status and its latest deploy |
| `deploys <app>` | The latest deploys: time, result and commit |
| `help` | The commands and the apps allowed here |

The number of deploys listed is the `chat.command_deploys` runtime setting (default 5).

## Who can see what

- A chat user is not a Levelrail user. Access belongs to the conversation, so anyone who can write in it can ask about its apps.
- Nothing is visible until you allow it. The list is the `chat.command_apps` runtime setting, and only `root` can change it.
- A channel limited to a project never shows apps outside that project.
- Deleting an app removes it from the list, so a new app with the same name starts hidden.
- Each person is rate limited per conversation.
- Only the person who typed the command sees the reply.
- Replies never include logs, variables, error text or commit messages.
- Every command, including a refused one, is written to the audit log.
