package domain

import (
	"errors"
	"fmt"
	"net/http"
)

// Canonical business error codes matching docs/02 §4.2.
const (
	ErrInvalidRequest         = "ERR_INVALID_REQUEST"
	ErrInvalidSlug            = "ERR_INVALID_SLUG"
	ErrInvalidPath            = "ERR_INVALID_PATH"
	ErrUnauthenticated        = "ERR_UNAUTHENTICATED"
	ErrTokenExpired           = "ERR_TOKEN_EXPIRED"
	ErrTokenRevoked           = "ERR_TOKEN_REVOKED"
	ErrForbidden              = "ERR_FORBIDDEN"
	ErrAccessPasswordRequired = "ERR_ACCESS_PASSWORD_REQUIRED"
	ErrAccessPasswordInvalid  = "ERR_ACCESS_PASSWORD_INVALID"
	ErrProjectNotFound        = "ERR_PROJECT_NOT_FOUND"
	ErrVersionNotFound        = "ERR_VERSION_NOT_FOUND"
	ErrShareNotFound          = "ERR_SHARE_NOT_FOUND"
	ErrCommentNotFound        = "ERR_COMMENT_NOT_FOUND"
	ErrPageSpecNotFound       = "ERR_PAGE_SPEC_NOT_FOUND"
	ErrWebhookNotFound        = "ERR_WEBHOOK_NOT_FOUND"
	ErrTokenNotFound          = "ERR_TOKEN_NOT_FOUND"
	ErrBlobNotFound           = "ERR_BLOB_NOT_FOUND"
	ErrProjectExpired         = "ERR_PROJECT_EXPIRED"
	ErrSlugConflict           = "ERR_SLUG_CONFLICT"
	ErrVersionActiveConflict  = "ERR_VERSION_ACTIVE_CONFLICT"
	ErrPublishSessionExpired  = "ERR_PUBLISH_SESSION_EXPIRED"
	ErrMissingBlobsIncomplete = "ERR_MISSING_BLOBS_INCOMPLETE"
	ErrBlobHashMismatch       = "ERR_BLOB_HASH_MISMATCH"
	ErrPayloadTooLarge        = "ERR_PAYLOAD_TOO_LARGE"
	ErrFileCountExceeded      = "ERR_FILE_COUNT_EXCEEDED"
	ErrArchiveUnsafe          = "ERR_ARCHIVE_UNSAFE"
	ErrForbiddenFile          = "ERR_FORBIDDEN_FILE"
	ErrSymlinkEscape          = "ERR_SYMLINK_ESCAPE"
	ErrPreflightBlocked       = "ERR_PREFLIGHT_BLOCKED"
	ErrRateLimited            = "ERR_RATE_LIMITED"
	ErrLocalPublishBusy       = "ERR_LOCAL_PUBLISH_BUSY"
	ErrInternal               = "ERR_INTERNAL"
)

type errorSpec struct {
	HTTPStatus int
	Retryable  bool
	DefaultMsg string
}

var errorSpecs = map[string]errorSpec{
	ErrInvalidRequest:         {http.StatusBadRequest, false, "invalid request"},
	ErrInvalidSlug:            {http.StatusBadRequest, false, "invalid project slug"},
	ErrInvalidPath:            {http.StatusBadRequest, false, "invalid relative path"},
	ErrUnauthenticated:        {http.StatusUnauthorized, false, "authentication required"},
	ErrTokenExpired:           {http.StatusUnauthorized, false, "token has expired"},
	ErrTokenRevoked:           {http.StatusUnauthorized, false, "token has been revoked"},
	ErrForbidden:              {http.StatusForbidden, false, "forbidden"},
	ErrAccessPasswordRequired: {http.StatusUnauthorized, false, "access password is required"},
	ErrAccessPasswordInvalid:  {http.StatusUnauthorized, false, "invalid access password"},
	ErrProjectNotFound:        {http.StatusNotFound, false, "project not found"},
	ErrVersionNotFound:        {http.StatusNotFound, false, "version not found"},
	ErrShareNotFound:          {http.StatusNotFound, false, "share link not found"},
	ErrCommentNotFound:        {http.StatusNotFound, false, "comment not found"},
	ErrPageSpecNotFound:       {http.StatusNotFound, false, "page spec not found"},
	ErrWebhookNotFound:        {http.StatusNotFound, false, "webhook not found"},
	ErrTokenNotFound:          {http.StatusNotFound, false, "api token not found"},
	ErrBlobNotFound:           {http.StatusNotFound, false, "blob not found"},
	ErrProjectExpired:         {http.StatusGone, false, "project or share link has expired"},
	ErrSlugConflict:           {http.StatusConflict, false, "project slug already exists"},
	ErrVersionActiveConflict:  {http.StatusConflict, false, "cannot delete active version without force=true"},
	ErrPublishSessionExpired:  {http.StatusGone, true, "publish upload session has expired"},
	ErrMissingBlobsIncomplete: {http.StatusConflict, true, "referenced blobs have not been uploaded yet"},
	ErrBlobHashMismatch:       {http.StatusUnprocessableEntity, true, "uploaded blob SHA-256 does not match expected hash"},
	ErrPayloadTooLarge:        {http.StatusRequestEntityTooLarge, false, "payload exceeds maximum allowed size"},
	ErrFileCountExceeded:      {http.StatusUnprocessableEntity, false, "file count exceeds maximum allowed limit"},
	ErrArchiveUnsafe:          {http.StatusUnprocessableEntity, false, "archive contains unsafe entries or exceeds safety limits"},
	ErrForbiddenFile:          {http.StatusUnprocessableEntity, false, "forbidden sensitive file blocked by security policy"},
	ErrSymlinkEscape:          {http.StatusUnprocessableEntity, false, "symlink escapes allowed root directory"},
	ErrPreflightBlocked:       {http.StatusUnprocessableEntity, false, "publish preflight check failed"},
	ErrRateLimited:            {http.StatusTooManyRequests, true, "rate limit exceeded"},
	ErrLocalPublishBusy:       {http.StatusConflict, true, "a publish job is already running for this local project"},
	ErrInternal:               {http.StatusInternalServerError, true, "internal server error"},
}

// AppError is the unified domain error carrying business code, HTTP status, retryability, and structured details.
type AppError struct {
	Code       string         `json:"code"`
	Message    string         `json:"message"`
	HTTPStatus int            `json:"-"`
	Retryable  bool           `json:"retryable"`
	Details    map[string]any `json:"details,omitempty"`
	Cause      error          `json:"-"`
}

// Error implements the error interface.
func (e *AppError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s (%v)", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Unwrap returns the underlying cause for errors.Is / errors.As.
func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// WithDetails attaches structured details to a copy of the AppError.
func (e *AppError) WithDetails(details map[string]any) *AppError {
	if e == nil {
		return nil
	}
	cp := *e
	if len(details) > 0 {
		cp.Details = make(map[string]any, len(e.Details)+len(details))
		for k, v := range e.Details {
			cp.Details[k] = v
		}
		for k, v := range details {
			cp.Details[k] = v
		}
	}
	return &cp
}

// WithDetail attaches a single key-value detail to a copy of the AppError.
func (e *AppError) WithDetail(key string, val any) *AppError {
	return e.WithDetails(map[string]any{key: val})
}

// WithCause wraps an underlying error.
func (e *AppError) WithCause(cause error) *AppError {
	if e == nil {
		return nil
	}
	cp := *e
	cp.Cause = cause
	return &cp
}

// NewError creates a new AppError for the given canonical code.
func NewError(code, message string) *AppError {
	spec, ok := errorSpecs[code]
	if !ok {
		spec = errorSpecs[ErrInternal]
		if code == "" {
			code = ErrInternal
		}
	}
	if message == "" {
		message = spec.DefaultMsg
	}
	return &AppError{
		Code:       code,
		Message:    message,
		HTTPStatus: spec.HTTPStatus,
		Retryable:  spec.Retryable,
	}
}

// WrapError creates a new AppError wrapping a cause error.
func WrapError(code, message string, cause error) *AppError {
	return NewError(code, message).WithCause(cause)
}

// HTTPStatusForCode returns the canonical HTTP status code for a business error code.
func HTTPStatusForCode(code string) int {
	if spec, ok := errorSpecs[code]; ok {
		return spec.HTTPStatus
	}
	return http.StatusInternalServerError
}

// RetryableForCode returns whether the given error code is retryable by default.
func RetryableForCode(code string) bool {
	if spec, ok := errorSpecs[code]; ok {
		return spec.Retryable
	}
	return false
}

// AsAppError extracts an *AppError from err, or wraps unknown errors into ERR_INTERNAL.
func AsAppError(err error) *AppError {
	if err == nil {
		return nil
	}
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return WrapError(ErrInternal, "internal server error", err)
}

// IsCode reports whether err is an *AppError with the specified business code.
func IsCode(err error, code string) bool {
	if err == nil {
		return false
	}
	var appErr *AppError
	return errors.As(err, &appErr) && appErr.Code == code
}
