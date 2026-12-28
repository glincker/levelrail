---
page_title: "levelrail_team Resource - levelrail"
subcategory: "Access"
description: |-
  A team.
---

# levelrail_team (Resource)

A team. Creating one needs a token that belongs to a user, who becomes its first owner.

## Example Usage

```terraform
resource "levelrail_team" "platform" {
  name = "platform"
}
```

## Argument Reference

### Required

- `name` (String) Team name.

## Attributes Reference

### Read-Only

- `id` (String) Team ID, which is also the import ID.

## Import

```shell
terraform import levelrail_team.platform <team-id>
```
