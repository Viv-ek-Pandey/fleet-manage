package platform

import (
	"errors"

	"github.com/Viv-ek-Pandey/fleet-config-service/internal/domain"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrAlreadyExists = errors.New("already exists")
	ErrSiteNotEmpty  = errors.New("site not empty")
	ErrInvalidAuthor = errors.New("invalid author")
)

type ValidationError struct {
	Errors []domain.FieldError
}

func (e *ValidationError) Error() string {
	return "validation failed"
}
