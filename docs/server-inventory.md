---
title: "Server inventory and records"
description: "What every server runs, which addresses and ports are in use, asset records and warranty dates, and certificate alerts for network devices."
"og:url": "https://docs.levelrail.com/server-inventory"
---

# Server inventory and records

The inventory, the address register and asset records need the root ability.

## Server inventory

Open the Servers page and choose **Server inventory** (`/nodes/inventory`). It lists each server's operating system, kernel, CPU cores, memory, disk, Docker version and addresses, including each network interface's addresses where the agent reports them, and filters by name, OS, kernel or address. **Export CSV** and **Export JSON** download it. The exports and the API also carry each server's boot time where known (`boot_time` in CSV, `boot_unix_seconds` in JSON).

A server whose last operating system upgrade needs a reboot is not marked in this table. It is listed on the [Status page](/status-page) for root users. The item clears once the server reports a boot time later than that upgrade, or a later upgrade run needs no reboot.

Details come from what each server's agent reports, so a server that has not reported yet shows as unknown. Each operating system release is marked supported, ending, ended or unknown, with the support date where one is known.

The API is `GET /api/v1/nodes/inventory`; add `?format=csv` for a file.

## IP and port register

`/nodes/addresses`, also linked from the inventory, lists the addresses and published ports in use and what uses them. Addresses come from servers, the mesh, network devices and cloud servers that Levelrail created. Conflicts are flagged, and **Export CSV** downloads the register.

The API is `GET /api/v1/network-register`; add `?format=csv` for a file.

## Asset records

Each server and network device can have a serial number, purchase date, warranty end date, rack or location, owner and cost. Dates use `YYYY-MM-DD`, and the other fields take up to 120 characters.

Edit a device's record on the Homelab page by opening the device. **Export CSV** and **Import CSV** there cover all records, servers included. An import is all or nothing: if any row has a problem, no row is saved.

A warranty that has ended, or ends within 30 days, is listed on the Status page. Set `APP_ATTENTION_WARRANTY_LEAD` to change the lead time.

| Route | Does |
| --- | --- |
| `GET /api/v1/asset-records` | Every server and device with its record; `?format=csv` for a file |
| `PUT /api/v1/asset-records/{kind}/{id}` | Save one record; `kind` is `server` or `device` |
| `POST /api/v1/asset-records/import` | Import a CSV in the export's format |

## Network device certificates

When Levelrail checks a network device, it also reads the certificate the device serves over TLS. It uses the port in the device address, else the port of an `https` admin URL, else 443.

A certificate close to its end, or past it, is listed on the Status page, and certificate expiry alert rules include it. Levelrail does not renew it: replace it on the device.

How often devices are checked is the `network.devices.check_interval` [runtime setting](/runtime-settings-networking).
