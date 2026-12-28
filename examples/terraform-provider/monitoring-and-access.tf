resource "levelrail_monitor" "site" {
  name             = "site"
  kind             = "http"
  url              = "https://example.com"
  interval_seconds = 60
}

resource "levelrail_team" "platform" {
  name = "platform"
}

resource "levelrail_registry_credential" "ghcr" {
  name          = "ghcr"
  registry_host = "ghcr.io"
  username      = "deploy-bot"
  password      = var.registry_password
}

variable "registry_password" {
  type      = string
  sensitive = true
}

resource "levelrail_log_drain" "web" {
  app_name = "web"
  type     = "http"
  target   = "https://logs.example.com/ingest"
}
