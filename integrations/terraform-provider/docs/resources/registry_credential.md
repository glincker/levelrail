---
page_title: "levelrail_registry_credential Resource - levelrail"
subcategory: "Access"
description: |-
  A saved login for a container registry.
---

# levelrail_registry_credential (Resource)

A saved login for a container registry. The password is never read back, so drift in it cannot be detected.

## Example Usage

```terraform
resource "levelrail_registry_credential" "ghcr" {
  name          = "ghcr"
  registry_host = "ghcr.io"
  username      = "deploy-bot"
  password      = var.registry_password
}
```

## Argument Reference

### Required

- `name` (String) Name apps refer to.
- `registry_host` (String) Registry host, for example ghcr.io.
- `username` (String) Registry user.
- `password` (String, Sensitive) Password or access token.

## Attributes Reference

### Read-Only

- `id` (String) Credential ID, which is also the import ID.

## Import

```shell
terraform import levelrail_registry_credential.ghcr <credential-id>
```
