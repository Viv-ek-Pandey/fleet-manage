package platform

import (
	"context"
	"encoding/json"
	"regexp"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Viv-ek-Pandey/fleet-config-service/internal/domain"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

type Repository interface {
	CreateSite(ctx context.Context, site *Site) (*Site, error)
	GetSite(ctx context.Context, id string) (*Site, error)
	ListSites(ctx context.Context) ([]Site, error)
	UpdateSite(ctx context.Context, id, name, timezone, updatedAt, updatedBy string) (*Site, error)
	DeleteSite(ctx context.Context, id string) error

	CreateDevice(ctx context.Context, device *Device, version *Version) (*DeviceWithConfig, error)
	GetDevice(ctx context.Context, id string) (*DeviceWithConfig, error)
	ListDevices(ctx context.Context, siteID string) ([]Device, error)
	UpdateDevice(ctx context.Context, id, name, updatedAt, updatedBy string) (*Device, error)
	DeleteDevice(ctx context.Context, id, deletedAt, updatedBy string) error
}

type Service struct {
	repository Repository
	clock      Clock
}

func NewService(repository Repository, clock Clock) *Service {
	if clock == nil {
		clock = realClock{}
	}
	return &Service{repository: repository, clock: clock}
}

func (s *Service) timestamp() string {
	return s.clock.Now().UTC().Format(time.RFC3339)
}

func ValidateAuthor(author string) bool {
	if utf8.RuneCountInString(author) < 1 || utf8.RuneCountInString(author) > 64 {
		return false
	}
	for _, char := range author {
		if !unicode.IsPrint(char) {
			return false
		}
	}
	return true
}

func validateName(field string, name string, errors *[]domain.FieldError) {
	length := utf8.RuneCountInString(name)
	if length < 1 || length > 100 {
		*errors = append(*errors, domain.FieldError{Field: field, Message: "must be 1 to 100 characters"})
	}
}

func validateID(field, id string, errors *[]domain.FieldError) {
	if !slugPattern.MatchString(id) {
		*errors = append(*errors, domain.FieldError{Field: field, Message: "must match ^[a-z0-9][a-z0-9-]{0,62}$"})
	}
}

func validateAuthor(author string) error {
	if !ValidateAuthor(author) {
		return ErrInvalidAuthor
	}
	return nil
}

func (s *Service) CreateSite(ctx context.Context, author string, id, name, timezone string) (*Site, error) {
	if err := validateAuthor(author); err != nil {
		return nil, err
	}
	var fieldErrors []domain.FieldError
	validateID("id", id, &fieldErrors)
	validateName("name", name, &fieldErrors)
	if _, err := time.LoadLocation(timezone); err != nil {
		fieldErrors = append(fieldErrors, domain.FieldError{Field: "timezone", Message: "must be a valid IANA timezone"})
	}
	if len(fieldErrors) != 0 {
		return nil, &ValidationError{Errors: fieldErrors}
	}
	now := s.timestamp()
	return s.repository.CreateSite(ctx, &Site{
		ID: id, Name: name, Timezone: timezone,
		CreatedAt: now, UpdatedAt: now, UpdatedBy: author,
	})
}

func (s *Service) GetSite(ctx context.Context, id string) (*Site, error) {
	return s.repository.GetSite(ctx, id)
}

func (s *Service) ListSites(ctx context.Context) ([]Site, error) {
	return s.repository.ListSites(ctx)
}

func (s *Service) UpdateSite(ctx context.Context, author, id, name, timezone string) (*Site, error) {
	if err := validateAuthor(author); err != nil {
		return nil, err
	}
	var fieldErrors []domain.FieldError
	validateName("name", name, &fieldErrors)
	if _, err := time.LoadLocation(timezone); err != nil {
		fieldErrors = append(fieldErrors, domain.FieldError{Field: "timezone", Message: "must be a valid IANA timezone"})
	}
	if len(fieldErrors) != 0 {
		return nil, &ValidationError{Errors: fieldErrors}
	}
	return s.repository.UpdateSite(ctx, id, name, timezone, s.timestamp(), author)
}

func (s *Service) DeleteSite(ctx context.Context, author, id string) error {
	if err := validateAuthor(author); err != nil {
		return err
	}
	return s.repository.DeleteSite(ctx, id)
}

func (s *Service) CreateDevice(ctx context.Context, author, siteID, id, name, deviceType string, config json.RawMessage) (*DeviceWithConfig, error) {
	if err := validateAuthor(author); err != nil {
		return nil, err
	}
	var fieldErrors []domain.FieldError
	validateID("id", id, &fieldErrors)
	validateName("name", name, &fieldErrors)
	if !domain.IsValidDeviceType(deviceType) {
		fieldErrors = append(fieldErrors, domain.FieldError{Field: "type", Message: "must be camera or sensor"})
	}

	canonical := config
	if len(canonical) == 0 {
		canonical = domain.DefaultConfig(deviceType)
	}
	if domain.IsValidDeviceType(deviceType) {
		validated, configErrors := domain.ParseAndValidate(deviceType, canonical)
		if len(configErrors) != 0 {
			for _, fieldError := range configErrors {
				fieldError.Field = "config." + fieldError.Field
				if fieldError.Field == "config." {
					fieldError.Field = "config"
				}
				fieldErrors = append(fieldErrors, fieldError)
			}
		} else {
			canonical = validated
		}
	}
	if len(fieldErrors) != 0 {
		return nil, &ValidationError{Errors: fieldErrors}
	}

	now := s.timestamp()
	device := &Device{
		ID: id, SiteID: siteID, Name: name, Type: deviceType,
		CurrentVersion: 1, CreatedAt: now, UpdatedAt: now, UpdatedBy: author,
	}
	version := &Version{
		DeviceID: id, Version: 1, Config: canonical, Author: author,
		Message: "Initial version", CreatedAt: now, RestoredFrom: nil,
	}
	return s.repository.CreateDevice(ctx, device, version)
}

func (s *Service) GetDevice(ctx context.Context, id string) (*DeviceWithConfig, error) {
	return s.repository.GetDevice(ctx, id)
}

func (s *Service) ListDevices(ctx context.Context, siteID string) ([]Device, error) {
	return s.repository.ListDevices(ctx, siteID)
}

func (s *Service) UpdateDevice(ctx context.Context, author, id, name string) (*Device, error) {
	if err := validateAuthor(author); err != nil {
		return nil, err
	}
	var fieldErrors []domain.FieldError
	validateName("name", name, &fieldErrors)
	if len(fieldErrors) != 0 {
		return nil, &ValidationError{Errors: fieldErrors}
	}
	return s.repository.UpdateDevice(ctx, id, name, s.timestamp(), author)
}

func (s *Service) DeleteDevice(ctx context.Context, author, id string) error {
	if err := validateAuthor(author); err != nil {
		return err
	}
	return s.repository.DeleteDevice(ctx, id, s.timestamp(), author)
}
