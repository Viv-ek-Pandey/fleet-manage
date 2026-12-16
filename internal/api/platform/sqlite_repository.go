package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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

func (r *SQLiteRepository) GetActiveDevice(ctx context.Context, id string) (*Device, error) {
	var device Device
	err := r.db.QueryRowContext(ctx, `SELECT d.id,d.site_id,d.name,d.type,d.created_at,d.updated_at,d.updated_by,
		COALESCE((SELECT MAX(v.version) FROM device_versions v WHERE v.device_id=d.id),0)
		FROM devices d WHERE d.id=? AND d.deleted_at IS NULL`, id).
		Scan(&device.ID, &device.SiteID, &device.Name, &device.Type, &device.CreatedAt, &device.UpdatedAt, &device.UpdatedBy, &device.CurrentVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get active device: %w", err)
	}
	return &device, nil
}

func (r *SQLiteRepository) GetCurrentVersion(ctx context.Context, id string) (*Version, error) {
	row := r.db.QueryRowContext(ctx, `SELECT device_id,version,config,author,message,created_at,restored_from
		FROM device_versions WHERE device_id=? ORDER BY version DESC LIMIT 1`, id)
	version, err := scanVersion(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get current version: %w", err)
	}
	return version, nil
}

func (r *SQLiteRepository) GetVersion(ctx context.Context, id string, versionNumber int) (*Version, error) {
	row := r.db.QueryRowContext(ctx, `SELECT device_id,version,config,author,message,created_at,restored_from
		FROM device_versions WHERE device_id=? AND version=?`, id, versionNumber)
	version, err := scanVersion(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get version: %w", err)
	}
	return version, nil
}

func (r *SQLiteRepository) ListVersions(ctx context.Context, id string, limit, before int) (*HistoryPage, error) {
	query := `SELECT device_id,version,config,author,message,created_at,restored_from
		FROM device_versions WHERE device_id=?`
	args := []any{id}
	if before > 0 {
		query += ` AND version < ?`
		args = append(args, before)
	}
	query += ` ORDER BY version DESC LIMIT ?`
	args = append(args, limit+1)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list versions: %w", err)
	}
	defer rows.Close()

	items := make([]Version, 0, limit)
	for rows.Next() {
		var version Version
		var config string
		var restoredFrom sql.NullInt64
		if err := rows.Scan(&version.DeviceID, &version.Version, &config, &version.Author, &version.Message, &version.CreatedAt, &restoredFrom); err != nil {
			return nil, fmt.Errorf("scan version: %w", err)
		}
		version.Config = json.RawMessage(config)
		if restoredFrom.Valid {
			value := int(restoredFrom.Int64)
			version.RestoredFrom = &value
		}
		items = append(items, version)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate versions: %w", err)
	}

	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	page := &HistoryPage{Items: items, NextBefore: nil}
	if hasMore && len(items) > 0 {
		next := items[len(items)-1].Version
		page.NextBefore = &next
	}
	return page, nil
}

func (r *SQLiteRepository) UpdateVersion(ctx context.Context, id string, baseVersion int, canonical json.RawMessage, author, message, updatedAt string, restoredFrom *int) (*VersionUpdate, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin update version: %w", err)
	}
	defer tx.Rollback()

	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM devices WHERE id=? AND deleted_at IS NULL)`, id).Scan(&active); err != nil {
		return nil, fmt.Errorf("check active device in transaction: %w", err)
	}
	if !active {
		return nil, ErrNotFound
	}

	var current Version
	var currentConfig string
	var restoredFromValue sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT device_id,version,config,author,message,created_at,restored_from
		FROM device_versions WHERE device_id=? ORDER BY version DESC LIMIT 1`, id).
		Scan(&current.DeviceID, &current.Version, &currentConfig, &current.Author, &current.Message, &current.CreatedAt, &restoredFromValue)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get current version in transaction: %w", err)
	}
	current.Config = json.RawMessage(currentConfig)
	if restoredFromValue.Valid {
		value := int(restoredFromValue.Int64)
		current.RestoredFrom = &value
	}

	if current.Version != baseVersion {
		return nil, &VersionConflictError{Current: &current}
	}
	if jsonBytesEqual(current.Config, canonical) {
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("commit no-op version update: %w", err)
		}
		return &VersionUpdate{Version: &current, Created: false}, nil
	}

	newVersion := current.Version + 1
	var restore any
	if restoredFrom != nil {
		restore = *restoredFrom
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_versions(device_id,version,config,author,message,created_at,restored_from)
		VALUES(?,?,?,?,?,?,?)`, id, newVersion, string(canonical), author, message, updatedAt, restore); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "constraint") {
			row := tx.QueryRowContext(ctx, `SELECT device_id,version,config,author,message,created_at,restored_from
				FROM device_versions WHERE device_id=? ORDER BY version DESC LIMIT 1`, id)
			conflict, scanErr := scanVersion(row)
			if scanErr == nil {
				return nil, &VersionConflictError{Current: conflict}
			}
		}
		return nil, fmt.Errorf("insert version: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE devices SET updated_at=?,updated_by=? WHERE id=? AND deleted_at IS NULL`,
		updatedAt, author, id); err != nil {
		return nil, fmt.Errorf("update device metadata after version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit version update: %w", err)
	}
	created := &Version{
		DeviceID: id, Version: newVersion, Config: canonical, Author: author,
		Message: message, CreatedAt: updatedAt, RestoredFrom: restoredFrom,
	}
	return &VersionUpdate{Version: created, Created: true}, nil
}

func jsonBytesEqual(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
