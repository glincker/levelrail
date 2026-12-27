---
page_title: "levelrail_stack Resource - levelrail"
subcategory: "Stacks"
description: |-
  A stack of a project that owns declared resources. Destroying it forgets the stack and leaves its resources running.
---

# levelrail_stack (Resource)

A stack of a project that owns declared resources. Destroying it forgets the stack and leaves its resources running.

The project must already exist. Setting `allow_prune`, `drift_policy` or `require_approval` needs an administrator, changing them later needs a root token, and destroying a stack needs an administrator. Install-wide stacks cannot be created with a token.

## Example Usage

```terraform
resource "levelrail_stack" "shop" {
  name         = "shop"
  project      = levelrail_project.shop.name
  drift_policy = "warn"
}
```

## Argument Reference

### Required

- `name` (String) Stack name.
- `project` (String) Name of the project that owns the stack.

### Optional

- `allow_prune` (Boolean) Allow applies to remove resources that are no longer declared.
- `drift_policy` (String) How drift is handled: warn or lock.
- `require_approval` (Boolean) Hold applies until they are approved.

## Attributes Reference

### Read-Only

- `id` (String) Identifier assigned by the provider.

## Import

Import by stack name.

```shell
terraform import levelrail_stack.example STACK_NAME
```
