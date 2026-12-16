package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

type SQLiteRepository struct {
	db *sql.DB
}

func NewSQLiteRepository(db *sql.DB) *SQLiteRepository {
	return &SQLiteRepository{db: db}
}

func (r *SQLiteRepository) CreateSite(ctx context.Context, site *Site) (*Site, error) {
	var exists bool
	if err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sites WHERE id = ?)`, site.ID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check site: %w", err)
	}
	if exists {
		return nil, ErrAlreadyExists
	}
	if _, err := r.db.ExecContext(ctx, `INSERT INTO sites(id,name,timezone,created_at,updated_at,updated_by) VALUES(?,?,?,?,?,?)`,
		site.ID, site.Name, site.Timezone, site.CreatedAt, site.UpdatedAt, site.UpdatedBy); err != nil {
		return nil, fmt.Errorf("create site: %w", err)
	}
	return site, nil
}

func (r *SQLiteRepository) GetSite(ctx context.Context, id string) (*Site, error) {
	var site Site
	err := r.db.QueryRowContext(ctx, `SELECT id,name,timezone,created_at,updated_at,updated_by FROM sites WHERE id=?`, id).
		Scan(&site.ID, &site.Name, &site.Timezone, &site.CreatedAt, &site.UpdatedAt, &site.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get site: %w", err)
	}
	return &site, nil
}

func (r *SQLiteRepository) ListSites(ctx context.Context) ([]Site, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,name,timezone,created_at,updated_at,updated_by FROM sites ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list sites: %w", err)
	}
	defer rows.Close()
	sites := make([]Site, 0)
	for rows.Next() {
		var site Site
		if err := rows.Scan(&site.ID, &site.Name, &site.Timezone, &site.CreatedAt, &site.UpdatedAt, &site.UpdatedBy); err != nil {
			return nil, fmt.Errorf("scan site: %w", err)
		}
		sites = append(sites, site)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sites: %w", err)
	}
	return sites, nil
}

func (r *SQLiteRepository) UpdateSite(ctx context.Context, id, name, timezone, updatedAt, updatedBy string) (*Site, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE sites SET name=?,timezone=?,updated_at=?,updated_by=? WHERE id=?`,
		name, timezone, updatedAt, updatedBy, id)
	if err != nil {
		return nil, fmt.Errorf("update site: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("update site rows: %w", err)
	}
	if affected == 0 {
		return nil, ErrNotFound
	}
	return r.GetSite(ctx, id)
}

func (r *SQLiteRepository) DeleteSite(ctx context.Context, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete site: %w", err)
	}
	defer tx.Rollback()

	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sites WHERE id=?)`, id).Scan(&exists); err != nil {
		return fmt.Errorf("check site: %w", err)
	}
	if !exists {
		return ErrNotFound
	}
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM devices WHERE site_id=? AND deleted_at IS NULL)`, id).Scan(&active); err != nil {
		return fmt.Errorf("check site devices: %w", err)
	}
	if active {
		return ErrSiteNotEmpty
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sites WHERE id=?`, id); err != nil {
		return fmt.Errorf("delete site: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete site: %w", err)
	}
	return nil
}

func (r *SQLiteRepository) CreateDevice(ctx context.Context, device *Device, version *Version) (*DeviceWithConfig, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin create device: %w", err)
	}
	defer tx.Rollback()

	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM devices WHERE id=?)`, device.ID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check device id: %w", err)
	}
	if exists {
		return nil, ErrAlreadyExists
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sites WHERE id=?)`, device.SiteID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check device site: %w", err)
	}
	if !exists {
		return nil, ErrNotFound
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO devices(id,site_id,name,type,created_at,updated_at,updated_by,deleted_at)
		VALUES(?,?,?,?,?,?,?,NULL)`,
		device.ID, device.SiteID, device.Name, device.Type, device.CreatedAt, device.UpdatedAt, device.UpdatedBy); err != nil {
		return nil, fmt.Errorf("insert device: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_versions(device_id,version,config,author,message,created_at,restored_from)
		VALUES(?,?,?,?,?,?,NULL)`,
		version.DeviceID, version.Version, string(version.Config), version.Author, version.Message, version.CreatedAt); err != nil {
		return nil, fmt.Errorf("insert initial version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit create device: %w", err)
	}
	return r.GetDevice(ctx, device.ID)
}

func scanVersion(row *sql.Row) (*Version, error) {
	var version Version
	var config string
	var restoredFrom sql.NullInt64
	if err := row.Scan(&version.DeviceID, &version.Version, &config, &version.Author, &version.Message, &version.CreatedAt, &restoredFrom); err != nil {
		return nil, err
	}
	version.Config = json.RawMessage(config)
	if restoredFrom.Valid {
		value := int(restoredFrom.Int64)
		version.RestoredFrom = &value
	}
	return &version, nil
}

func (r *SQLiteRepository) GetDevice(ctx context.Context, id string) (*DeviceWithConfig, error) {
	var device Device
	err := r.db.QueryRowContext(ctx, `SELECT d.id,d.site_id,d.name,d.type,d.created_at,d.updated_at,d.updated_by,
		COALESCE((SELECT MAX(v.version) FROM device_versions v WHERE v.device_id=d.id),0)
		FROM devices d WHERE d.id=? AND d.deleted_at IS NULL`, id).
		Scan(&device.ID, &device.SiteID, &device.Name, &device.Type, &device.CreatedAt, &device.UpdatedAt, &device.UpdatedBy, &device.CurrentVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get device: %w", err)
	}

	row := r.db.QueryRowContext(ctx, `SELECT device_id,version,config,author,message,created_at,restored_from
		FROM device_versions WHERE device_id=? ORDER BY version DESC LIMIT 1`, id)
	version, err := scanVersion(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get current version: %w", err)
	}
	return &DeviceWithConfig{Device: device, Current: *version}, nil
}

func (r *SQLiteRepository) ListDevices(ctx context.Context, siteID string) ([]Device, error) {
	var siteExists bool
	if err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sites WHERE id=?)`, siteID).Scan(&siteExists); err != nil {
		return nil, fmt.Errorf("check site for device list: %w", err)
	}
	if !siteExists {
		return nil, ErrNotFound
	}
	rows, err := r.db.QueryContext(ctx, `SELECT d.id,d.site_id,d.name,d.type,d.created_at,d.updated_at,d.updated_by,
		COALESCE((SELECT MAX(v.version) FROM device_versions v WHERE v.device_id=d.id),0)
		FROM devices d WHERE d.site_id=? AND d.deleted_at IS NULL ORDER BY d.id`, siteID)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	defer rows.Close()
	devices := make([]Device, 0)
	for rows.Next() {
		var device Device
		if err := rows.Scan(&device.ID, &device.SiteID, &device.Name, &device.Type, &device.CreatedAt, &device.UpdatedAt, &device.UpdatedBy, &device.CurrentVersion); err != nil {
			return nil, fmt.Errorf("scan device: %w", err)
		}
		devices = append(devices, device)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate devices: %w", err)
	}
	return devices, nil
}

func (r *SQLiteRepository) UpdateDevice(ctx context.Context, id, name, updatedAt, updatedBy string) (*Device, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE devices SET name=?,updated_at=?,updated_by=? WHERE id=? AND deleted_at IS NULL`,
		name, updatedAt, updatedBy, id)
	if err != nil {
		return nil, fmt.Errorf("update device: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("update device rows: %w", err)
	}
	if affected == 0 {
		return nil, ErrNotFound
	}
	full, err := r.GetDevice(ctx, id)
	if err != nil {
		return nil, err
	}
	return &full.Device, nil
}

func (r *SQLiteRepository) DeleteDevice(ctx context.Context, id, deletedAt, updatedBy string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE devices SET deleted_at=?,updated_at=?,updated_by=? WHERE id=? AND deleted_at IS NULL`,
		deletedAt, deletedAt, updatedBy, id)
	if err != nil {
		return fmt.Errorf("soft delete device: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("soft delete device rows: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}
