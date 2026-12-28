-- Scheduled SNMP readings. -1 means the device reported no such value.
CREATE TABLE network_device_snmp_samples (
    device_id      TEXT NOT NULL,
    at             TEXT NOT NULL,
    supply_percent INTEGER NOT NULL DEFAULT -1,
    temp_celsius   INTEGER NOT NULL DEFAULT -1,
    PRIMARY KEY (device_id, at)
);
