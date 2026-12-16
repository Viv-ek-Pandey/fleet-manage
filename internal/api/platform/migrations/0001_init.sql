CREATE TABLE sites (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    timezone TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL
);

CREATE TABLE devices (
    id TEXT PRIMARY KEY,
    site_id TEXT NOT NULL REFERENCES sites(id),
    name TEXT NOT NULL,
    type TEXT NOT NULL CHECK (type IN ('camera', 'sensor')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL,
    deleted_at TEXT
);

CREATE TABLE device_versions (
    device_id TEXT NOT NULL REFERENCES devices(id),
    version INTEGER NOT NULL,
    config TEXT NOT NULL,
    author TEXT NOT NULL,
    message TEXT NOT NULL,
    created_at TEXT NOT NULL,
    restored_from INTEGER,
    PRIMARY KEY (device_id, version)
);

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
