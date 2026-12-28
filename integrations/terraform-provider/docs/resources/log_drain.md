---
page_title: "levelrail_log_drain Resource - levelrail"
subcategory: "Observability"
description: |-
  Forwards one app's logs to an external endpoint.
---

# levelrail_log_drain (Resource)

Forwards one app's logs to an external endpoint. The target and secrets are kept from the configuration, so drift in them is not detected.

## Example Usage

```terraform
resource "levelrail_log_drain" "web" {
  app_name = "web"
  type     = "http"
  target   = "https://logs.example.com/ingest"
}
```

## Argument Reference

### Required

- `app_name` (String) App whose logs are forwarded, also the import ID.
- `type` (String) Drain kind, for example http, syslog, splunk or elasticsearch.
- `target` (String, Sensitive) Endpoint URL or address.

### Optional

- `enabled` (Boolean) Whether logs are sent. Defaults to true.
- `header_name` (String) Extra HTTP header name.
- `header_value` (String, Sensitive) Value of the extra header.
- `token` (String, Sensitive) Splunk HEC token.
- `index` (String) Index, for splunk.
- `username` (String) Basic auth user, for elasticsearch.

## Import

```shell
terraform import levelrail_log_drain.web web
```
