package platform

import (
	"encoding/json"
	"time"
)

type Site struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Timezone  string `json:"timezone"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	UpdatedBy string `json:"updated_by"`
}

type Device struct {
	ID             string `json:"id"`
	SiteID         string `json:"site_id"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	CurrentVersion int    `json:"current_version"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
	UpdatedBy      string `json:"updated_by"`
}

type Version struct {
	DeviceID     string          `json:"device_id"`
	Version      int             `json:"version"`
	Config       json.RawMessage `json:"config"`
	Author       string          `json:"author"`
	Message      string          `json:"message"`
	CreatedAt    string          `json:"created_at"`
	RestoredFrom *int            `json:"restored_from"`
}

type DeviceWithConfig struct {
	Device
	Current Version `json:"current"`
}

type VersionUpdate struct {
	Version *Version
	Created bool
}

type HistoryPage struct {
	Items      []Version `json:"items"`
	NextBefore *int      `json:"next_before"`
}

type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time {
	return time.Now()
}
