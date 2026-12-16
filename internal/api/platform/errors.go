package platform

import (
	"errors"

	"github.com/Viv-ek-Pandey/fleet-config-service/internal/domain"
)

var (
	ErrNotFound        = errors.New("not found")
	ErrAlreadyExists   = errors.New("already exists")
	ErrSiteNotEmpty    = errors.New("site not empty")
	ErrInvalidAuthor   = errors.New("invalid author")
	ErrVersionConflict = errors.New("version conflict")
)

type ValidationError struct {
	Errors []domain.FieldError
}

func (e *ValidationError) Error() string {
	return "validation failed"
}

type VersionConflictError struct {
	Current *Version
}

func (e *VersionConflictError) Error() string {
	return "version conflict"
}
