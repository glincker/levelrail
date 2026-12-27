---
page_title: "levelrail_notification_channel Resource - levelrail"
subcategory: "Alerts"
description: |-
  A destination for deploy and alert notifications. The destination and secret are never read back, so drift in them cannot be detected.
---

# levelrail_notification_channel (Resource)

A destination for deploy and alert notifications. The destination and secret are never read back, so drift in them cannot be detected.

## Example Usage

```terraform
resource "levelrail_notification_channel" "ops" {
  name       = "ops"
  kind       = "slack"
  notify_url = var.slack_webhook_url
}
```

## Argument Reference

### Required

- `name` (String) Label of the channel.
- `kind` (String) Channel kind, for example slack, discord, generic, email or webpush.

### Optional

- `notify_url` (String) Webhook URL, key or address, depending on kind. Required except for webpush. Stored in state from your configuration. Sensitive.
- `enabled` (Boolean) Whether the channel sends. Default true.
- `interactive_approvals` (Boolean) Slack and Discord only: allow approving deploys from the chat. Needs a root token.
- `interactive_secret` (String) Slack signing secret or Discord public key. Stored in state from your configuration. Sensitive.
- `notify_device_login` (Boolean) Send a notice when a CLI login awaits approval. Needs a root token.
- `notify_device_login_expired` (Boolean) Send a notice when a CLI login expired unapproved. Needs a root token.
- `project_id` (String) Limit the channel to one project. Empty means the whole instance.
- `message_template` (String) Text that replaces the default deploy and alert messages.

## Attributes Reference

### Read-Only

- `id` (String) Identifier assigned by the provider.

## Import

Import by channel ID. The API value of the destination is never read, so set `notify_url` in the configuration.

```shell
terraform import levelrail_notification_channel.example CHANNEL_ID
```
