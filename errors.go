package synapseadmin

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// now is swapped out in tests.
var now = time.Now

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
	// ErrCodeUnsupportedRoomVersion means the server can't create rooms of
	// the requested version.
	ErrCodeUnsupportedRoomVersion = "M_UNSUPPORTED_ROOM_VERSION"
)

// Error is a non-2xx response from the homeserver. ErrCode and Message come
// from the standard Matrix error body when there is one.
type Error struct {
	StatusCode int
	ErrCode    string
	Message    string
	// RetryAfter is how long the server asked us to wait, from retry_after_ms
	// or a Retry-After header (seconds or an HTTP date). Zero when not given.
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
		if m.RetryAfterMs > 0 && m.RetryAfterMs <= int64(math.MaxInt64/time.Millisecond) {
			e.RetryAfter = time.Duration(m.RetryAfterMs) * time.Millisecond
		}
	} else {
		s := strings.ToValidUTF8(strings.TrimSpace(string(body)), "\uFFFD")
		if len(s) > 200 {
			s = truncateUTF8(s, 200) + "..."
		}
		e.Body = s
	}
	if e.RetryAfter == 0 {
		e.RetryAfter = parseRetryAfter(resp.Header.Get("Retry-After"))
	}
	return e
}

// parseRetryAfter reads a Retry-After value, either delay seconds or an
// HTTP date. It returns 0 when the value is missing, invalid or in the past.
func parseRetryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
		if secs <= 0 || secs > int64(math.MaxInt64/time.Second) {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := t.Sub(now()); d > 0 {
			return d
		}
	}
	return 0
}

// truncateUTF8 cuts s to at most n bytes without splitting a character.
func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// Back up at most to the start of one character.
	for i := 0; i < utf8.UTFMax-1 && n > 0 && !utf8.RuneStart(s[n]); i++ {
		n--
	}
	return s[:n]
}
