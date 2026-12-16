package platform

import (
	"context"
	"path/filepath"
	"testing"
)

func TestMigrationsAndSQLiteConstraints(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDatabase(ctx, filepath.Join(t.TempDir(), "fleet.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	assertPragma := func(name string, want any) {
		t.Helper()
		var got any
		if err := db.QueryRowContext(ctx, "PRAGMA "+name).Scan(&got); err != nil {
			t.Fatalf("read pragma %s: %v", name, err)
		}
		if got != want {
			t.Fatalf("pragma %s = %v, want %v", name, got, want)
		}
	}
	assertPragma("journal_mode", "wal")
	assertPragma("busy_timeout", int64(sqliteBusyTimeoutMS))
	assertPragma("foreign_keys", int64(1))

	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	for _, table := range []string{"schema_migrations", "sites", "devices", "device_versions"} {
		var exists int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if exists != 1 {
			t.Errorf("table %q does not exist", table)
		}
	}

	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatalf("reapply migrations: %v", err)
	}
	var migrationCount int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations").Scan(&migrationCount); err != nil {
		t.Fatal(err)
	}
	if migrationCount != 2 {
		t.Fatalf("migration count after restart = %d, want 2", migrationCount)
	}

	_, err = db.ExecContext(ctx, `INSERT INTO sites(id, name, timezone, created_at, updated_at, updated_by)
		VALUES ('site-1', 'Site', 'UTC', 'now', 'now', 'tester')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO devices(id, site_id, name, type, created_at, updated_at, updated_by)
		VALUES ('device-1', 'site-1', 'Device', 'camera', 'now', 'now', 'tester')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO device_versions(device_id, version, config, author, message, created_at)
		VALUES ('device-1', 1, '{}', 'tester', '', 'now')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO device_versions(device_id, version, config, author, message, created_at)
		VALUES ('device-1', 1, '{}', 'tester', '', 'now')`); err == nil {
		t.Fatal("duplicate device version was accepted")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO devices(id, site_id, name, type, created_at, updated_at, updated_by)
		VALUES ('wrong-type', 'site-1', 'Device', 'thermostat', 'now', 'now', 'tester')`); err == nil {
		t.Fatal("unsupported device type was accepted")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO devices(id, site_id, name, type, created_at, updated_at, updated_by)
		VALUES ('orphan', 'missing-site', 'Device', 'sensor', 'now', 'now', 'tester')`); err == nil {
		t.Fatal("device with an unknown site was accepted")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM devices WHERE id = 'device-1'"); err == nil {
		t.Fatal("hard-deleting a device ID was accepted")
	}
	if _, err := db.ExecContext(ctx, "UPDATE device_versions SET message = 'changed' WHERE device_id = 'device-1' AND version = 1"); err == nil {
		t.Fatal("updating an existing version was accepted")
	}
}
