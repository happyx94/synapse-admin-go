package synapseadmin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Common Matrix error codes returned by the admin API.
const (
	ErrCodeForbidden       = "M_FORBIDDEN"
	ErrCodeUnknownToken    = "M_UNKNOWN_TOKEN"
	ErrCodeMissingToken    = "M_MISSING_TOKEN"
	ErrCodeNotFound        = "M_NOT_FOUND"
	ErrCodeLimitExceeded   = "M_LIMIT_EXCEEDED"
	ErrCodeInvalidParam    = "M_INVALID_PARAM"
	ErrCodeMissingParam    = "M_MISSING_PARAM"
	ErrCodeUnknown         = "M_UNKNOWN"
	ErrCodeUnrecognized    = "M_UNRECOGNIZED"
	ErrCodeUserInUse       = "M_USER_IN_USE"
	ErrCodeInvalidUsername = "M_INVALID_USERNAME"
	ErrCodeBadJSON         = "M_BAD_JSON"
	ErrCodeNotJSON         = "M_NOT_JSON"
	ErrCodeUserDeactivated = "M_USER_DEACTIVATED"
)

// Error is a non-2xx response from the homeserver. ErrCode and Message come
// from the standard Matrix error body when there is one.
type Error struct {
	StatusCode int
	ErrCode    string
	Message    string
	// RetryAfter is set for rate limited responses, from retry_after_ms or
	// the Retry-After header.
	RetryAfter time.Duration
	// Body holds the start of a response body that was not a Matrix error.
	Body string
}

func (e *Error) Error() string {
	switch {
	case e.ErrCode != "" && e.Message != "":
		return fmt.Sprintf("synapseadmin: %d %s: %s", e.StatusCode, e.ErrCode, e.Message)
	case e.ErrCode != "":
		return fmt.Sprintf("synapseadmin: %d %s", e.StatusCode, e.ErrCode)
	case e.Body != "":
		return fmt.Sprintf("synapseadmin: %d: %s", e.StatusCode, e.Body)
	default:
		return fmt.Sprintf("synapseadmin: %d %s", e.StatusCode, http.StatusText(e.StatusCode))
	}
}

// Is reports whether target is an *Error with the same ErrCode, so callers
// can write errors.Is(err, &synapseadmin.Error{ErrCode: synapseadmin.ErrCodeNotFound}).
// A target with an empty ErrCode matches on StatusCode instead.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok {
		return false
	}
	if t.ErrCode != "" {
		return e.ErrCode == t.ErrCode
	}
	return t.StatusCode != 0 && e.StatusCode == t.StatusCode
}

// HasErrCode reports whether err is (or wraps) an *Error with the given code.
func HasErrCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.ErrCode == code
}

// IsNotFound reports whether err is a 404 or an M_NOT_FOUND error.
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.ErrCode == ErrCodeNotFound || e.StatusCode == http.StatusNotFound)
}

// IsForbidden reports whether the token is not a server admin or the action
// is not allowed.
func IsForbidden(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.ErrCode == ErrCodeForbidden || e.StatusCode == http.StatusForbidden)
}

// IsRateLimited reports whether err is a 429 or M_LIMIT_EXCEEDED error.
func IsRateLimited(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.ErrCode == ErrCodeLimitExceeded || e.StatusCode == http.StatusTooManyRequests)
}

func newError(resp *http.Response, body []byte) *Error {
	e := &Error{StatusCode: resp.StatusCode}
	var m struct {
		ErrCode      string `json:"errcode"`
		Error        string `json:"error"`
		RetryAfterMs int64  `json:"retry_after_ms"`
	}
	if json.Unmarshal(body, &m) == nil && m.ErrCode != "" {
		e.ErrCode = m.ErrCode
		e.Message = m.Error
		if m.RetryAfterMs > 0 {
			e.RetryAfter = time.Duration(m.RetryAfterMs) * time.Millisecond
		}
	} else {
		s := strings.TrimSpace(string(body))
		if len(s) > 200 {
			s = s[:200] + "..."
		}
		e.Body = s
	}
	if e.RetryAfter == 0 {
		if v := resp.Header.Get("Retry-After"); v != "" {
			if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
				e.RetryAfter = time.Duration(secs) * time.Second
			}
		}
	}
	return e
}
