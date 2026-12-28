---
page_title: "levelrail_monitor Resource - levelrail"
subcategory: "Observability"
description: |-
  An uptime monitor or heartbeat.
---

# levelrail_monitor (Resource)

An uptime monitor or heartbeat.

## Example Usage

```terraform
resource "levelrail_monitor" "site" {
  name = "site"
  kind = "http"
  url  = "https://example.com"
}
```

## Argument Reference

### Required

- `name` (String) Label of the monitor.
- `kind` (String) Check kind, for example http, tcp or heartbeat. Changing it replaces the monitor.

### Optional

- `interval_seconds` (Number) Seconds between checks.
- `timeout_ms` (Number) Time one check may take, in milliseconds.
- `enabled` (Boolean) Whether checks run.
- `url` (String) URL of an http check.
- `method` (String) HTTP method of an http check.
- `contains` (String) Text an http response body must contain.
- `host` (String) Host of a tcp check.
- `port` (Number) Port of a tcp check.
- `grace_seconds` (Number) How late a heartbeat may be.

## Attributes Reference

### Read-Only

- `id` (String) Monitor ID, which is also the import ID.
- `ping_path` (String, Sensitive) Heartbeat ping path with its token, returned only on create.

## Import

```shell
terraform import levelrail_monitor.site <monitor-id>
```
