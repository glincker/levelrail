---
page_title: "levelrail_backup_target Resource - levelrail"
subcategory: "Backups"
description: |-
  A place backups are written to. Credentials are never read back, so drift in them cannot be detected.
---

# levelrail_backup_target (Resource)

A place backups are written to. Credentials are never read back, so drift in them cannot be detected. Creating one needs a token with `write:sensitive`.

## Example Usage

```terraform
resource "levelrail_backup_target" "offsite" {
  name              = "offsite"
  provider_kind     = "aws"
  region            = "us-east-1"
  bucket            = "my-backups"
  access_key_id     = var.backup_access_key_id
  secret_access_key = var.backup_secret_access_key
}
```

## Argument Reference

### Required

- `name` (String) Label of the target.
- `provider_kind` (String) Storage kind, for example aws, custom, sftp, webdav, azure, local or share.
- `bucket` (String) Bucket, container or directory, depending on the kind.

### Optional

- `endpoint` (String) Endpoint URL or host for kinds that need one.
- `region` (String) Region, for kinds that use one.
- `host_key` (String) Pinned SSH host key of an sftp target.
- `share_id` (String) ID of a registered network share, for kind share.
- `access_key_id` (String) Access key ID, or the user name for sftp. Sensitive.
- `secret_access_key` (String) Secret access key, or the password. Sensitive.
- `private_key` (String) SFTP private key. Sensitive.
- `private_key_passphrase` (String) Passphrase of the SFTP private key. Sensitive.
- `ca_bundle` (String) PEM bundle for webdav targets. Sensitive.
- `encrypt_dumps` (Boolean) Encrypt new database dumps.
- `incremental_volumes` (Boolean) Back up volumes incrementally and encrypted.

## Attributes Reference

### Read-Only

- `id` (String) Identifier assigned by the provider.

## Import

Import by target ID. Set the credentials in the configuration, since the API never returns them.

```shell
terraform import levelrail_backup_target.example TARGET_ID
```
