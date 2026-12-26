variable "backup_access_key_id" {
  type      = string
  sensitive = true
}

variable "backup_secret_access_key" {
  type      = string
  sensitive = true
}

resource "levelrail_backup_target" "offsite" {
  name              = "offsite"
  provider_kind     = "aws"
  region            = "us-east-1"
  bucket            = "my-backups"
  access_key_id     = var.backup_access_key_id
  secret_access_key = var.backup_secret_access_key
}
