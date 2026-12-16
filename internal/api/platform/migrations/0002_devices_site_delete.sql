CREATE TABLE devices_new (
    id TEXT PRIMARY KEY,
    site_id TEXT REFERENCES sites(id) ON DELETE SET NULL,
    name TEXT NOT NULL,
    type TEXT NOT NULL CHECK (type IN ('camera', 'sensor')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL,
    deleted_at TEXT
);

CREATE TABLE device_versions_new (
    device_id TEXT NOT NULL REFERENCES devices_new(id),
    version INTEGER NOT NULL,
    config TEXT NOT NULL,
    author TEXT NOT NULL,
    message TEXT NOT NULL,
    created_at TEXT NOT NULL,
    restored_from INTEGER,
    PRIMARY KEY (device_id, version)
);

INSERT INTO devices_new(id,site_id,name,type,created_at,updated_at,updated_by,deleted_at)
SELECT id,site_id,name,type,created_at,updated_at,updated_by,deleted_at FROM devices;

INSERT INTO device_versions_new(device_id,version,config,author,message,created_at,restored_from)
SELECT device_id,version,config,author,message,created_at,restored_from FROM device_versions;

DROP TABLE device_versions;
DROP TABLE devices;
ALTER TABLE devices_new RENAME TO devices;
ALTER TABLE device_versions_new RENAME TO device_versions;

CREATE TRIGGER devices_id_immutable
BEFORE UPDATE OF id ON devices
BEGIN
    SELECT RAISE(ABORT, 'device IDs are permanent');
END;

CREATE TRIGGER devices_no_hard_delete
BEFORE DELETE ON devices
BEGIN
    SELECT RAISE(ABORT, 'devices must be soft-deleted');
END;

CREATE TRIGGER device_versions_no_update
BEFORE UPDATE ON device_versions
BEGIN
    SELECT RAISE(ABORT, 'device versions are append-only');
END;

CREATE TRIGGER device_versions_no_delete
BEFORE DELETE ON device_versions
BEGIN
    SELECT RAISE(ABORT, 'device versions are append-only');
END;
