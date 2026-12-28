package provider

import "errors"

var (
	ErrInvalidRequest         = errors.New("invalid inference request")
	ErrUnavailable            = errors.New("provider unavailable")
	ErrTimeout                = errors.New("provider request timed out")
	ErrUnsupported            = errors.New("operation not supported")
	ErrProviderAuthentication = errors.New("provider authentication failed")
	ErrRateLimited            = errors.New("provider rate limit exceeded")
)
