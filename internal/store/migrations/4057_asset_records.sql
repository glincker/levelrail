-- What the operator records about a server or a network device. It goes when its owner goes.
CREATE TABLE asset_records (
    kind           TEXT NOT NULL CHECK (kind IN ('server', 'device')),
    id             TEXT NOT NULL,
    serial         TEXT NOT NULL DEFAULT '',
    purchased_on   TEXT NOT NULL DEFAULT '',
    warranty_until TEXT NOT NULL DEFAULT '',
    rack           TEXT NOT NULL DEFAULT '',
    owner          TEXT NOT NULL DEFAULT '',
    cost           TEXT NOT NULL DEFAULT '',
    updated_at     TEXT NOT NULL,
    PRIMARY KEY (kind, id)
);

CREATE TRIGGER asset_records_server_removed AFTER DELETE ON nodes
BEGIN
    DELETE FROM asset_records WHERE kind = 'server' AND id = OLD.id;
END;

CREATE TRIGGER asset_records_device_removed AFTER DELETE ON network_devices
BEGIN
    DELETE FROM asset_records WHERE kind = 'device' AND id = OLD.id;
END;
