---
title: "Network devices"
description: "Keep routers, switches, access points and IoT gear next to your servers, see which ones answer and read them over SNMP."
"og:url": "https://docs.levelrail.com/network-devices"
---

Add your network gear to Levelrail and see on one page whether it answers. Open **Homelab** in the dashboard, or use the CLI. Adding, changing, deleting and scanning need a root token or admin session.

## Add a device

```bash
levelrail-cli network-devices add --name core-switch --address 192.168.1.2 --kind switch
levelrail-cli network-devices list
```

`--kind` is `router`, `switch`, `access_point`, `iot` or `other` (the default). `--address` is an IP or host name with an optional port. `--admin-url` stores the device's admin page, and the check then uses HTTP instead of TCP.

## Find devices

```bash
levelrail-cli network-devices scan
levelrail-cli network-devices scan --cidr 192.168.1.0/24
```

The scan looks for hosts with open web ports. It only covers private ranges this server is on, `/22` or smaller.

## Ports and address changes

```bash
levelrail-cli network-devices ports status
levelrail-cli network-devices ports open          # prints the plan
levelrail-cli network-devices ports open --yes    # asks the router to forward the web ports
levelrail-cli network-devices lan-address         # shows whether this server's address moved
```

`ports close` removes the forwards. Forwarding ports makes this server reachable from the internet, so read the plan before you confirm.

## SNMP

A device can also be read over SNMP v2c or v3, saved with `PUT /api/v1/network-devices/{id}/snmp`. Stored secrets are never returned by the API.

## Related

- [Router and switch config backups](/device-config-backups)
- [API reference](/api-reference)
