variable "slack_webhook_url" {
  type      = string
  sensitive = true
}

resource "levelrail_notification_channel" "ops" {
  name       = "ops"
  kind       = "slack"
  notify_url = var.slack_webhook_url
}
