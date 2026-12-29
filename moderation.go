package synapseadmin

import (
	"context"
	"encoding/json"
	"net/http"
)

// SetSuspended suspends (true) or unsuspends (false) a local account. A suspended
// user can't send invites, join or knock on rooms, send messages, change
// profile data, or redact other people's messages. User.Suspended shows the
// current state.
func (s *UsersService) SetSuspended(ctx context.Context, userID string, suspend bool) error {
	return s.c.Do(ctx, http.MethodPut, "/_synapse/admin/v1/suspend/"+seg(userID), nil,
		map[string]any{"suspend": suspend}, nil)
}

// RedactRequest is the body of POST /_synapse/admin/v1/user/<user_id>/redact.
type RedactRequest struct {
	// Rooms to redact in. Empty means every room the user is joined to or
	// banned from.
	Rooms []string
	// Reason is added to each redaction event and is visible to users.
	Reason string
	// Limit caps how many of the user's events are searched per room, newest
	// first. Zero uses the server default of 1000.
	Limit int
	// UseAdmin sends the redactions as the admin instead of puppeting the
	// user. Remote users are always redacted by the admin.
	UseAdmin bool
	// AfterTS and BeforeTS limit redaction to events sent at or after / at or
	// before these times, in Unix milliseconds. They need Synapse 1.157 or
	// newer; older servers ignore them and redact everything in Rooms.
	AfterTS  *int64
	BeforeTS *int64
}

func (r RedactRequest) body() map[string]any {
	rooms := r.Rooms
	if rooms == nil {
		rooms = []string{} // Synapse requires the key; [] means all rooms.
	}
	b := map[string]any{"rooms": rooms}
	if r.Reason != "" {
		b["reason"] = r.Reason
	}
	if r.Limit > 0 {
		b["limit"] = r.Limit
	}
	if r.UseAdmin {
		b["use_admin"] = true
	}
	if r.AfterTS != nil {
		b["after_ts"] = *r.AfterTS
	}
	if r.BeforeTS != nil {
		b["before_ts"] = *r.BeforeTS
	}
	return b
}

// Redact starts a background job that redacts a user's events and returns its
// redact ID. Poll RedactStatus until Done reports true.
func (s *UsersService) Redact(ctx context.Context, userID string, req RedactRequest) (string, error) {
	var r struct {
		RedactID string `json:"redact_id"`
	}
	err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/user/"+seg(userID)+"/redact", nil, req.body(), &r)
	return r.RedactID, err
}

// Redaction job states. They match the delete status values.
const (
	RedactStatusScheduled = "scheduled"
	RedactStatusActive    = "active"
	RedactStatusComplete  = "complete"
	RedactStatusFailed    = "failed"
)

// RedactStatus is the state of one redaction job.
type RedactStatus struct {
	Status string `json:"status"`
	// FailedRedactions maps event IDs that could not be redacted to the
	// reason, once Status is "complete".
	FailedRedactions map[string]string `json:"failed_redactions"`
	// Error describes why the job failed when Status is "failed".
	Error string `json:"error"`
}

// Done reports whether the job finished, successfully or not.
func (r *RedactStatus) Done() bool {
	return r.Status == RedactStatusComplete || r.Status == RedactStatusFailed
}

// RedactStatus returns the state of a redaction job. Synapse keeps it for up
// to 24 hours after the job ends, or until it restarts; after that the call
// fails with a not found error.
func (s *UsersService) RedactStatus(ctx context.Context, redactID string) (*RedactStatus, error) {
	var r RedactStatus
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/user/redact_status/"+seg(redactID), nil, nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// RatelimitOverride replaces the rc_message rate limit for one local user.
// MessagesPerSecond 0 turns off all rate limiting for the user.
type RatelimitOverride struct {
	MessagesPerSecond int `json:"messages_per_second"`
	BurstCount        int `json:"burst_count"`
}

// RatelimitOverride returns the user's override, or nil when none is set and
// the server's global limits apply.
func (s *UsersService) RatelimitOverride(ctx context.Context, userID string) (*RatelimitOverride, error) {
	var r struct {
		MessagesPerSecond *int `json:"messages_per_second"`
		BurstCount        *int `json:"burst_count"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/users/"+seg(userID)+"/override_ratelimit", nil, nil, &r); err != nil {
		return nil, err
	}
	if r.MessagesPerSecond == nil && r.BurstCount == nil {
		return nil, nil
	}
	o := &RatelimitOverride{}
	if r.MessagesPerSecond != nil {
		o.MessagesPerSecond = *r.MessagesPerSecond
	}
	if r.BurstCount != nil {
		o.BurstCount = *r.BurstCount
	}
	return o, nil
}

// SetRatelimitOverride sets the user's override and returns what Synapse
// stored. Both values must be zero or more; set both to 0 to turn off rate
// limiting for the user.
func (s *UsersService) SetRatelimitOverride(ctx context.Context, userID string, o RatelimitOverride) (*RatelimitOverride, error) {
	var r RatelimitOverride
	if err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/users/"+seg(userID)+"/override_ratelimit", nil, o, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// DeleteRatelimitOverride removes the user's override so the global limits
// apply again. It does not turn rate limiting off.
func (s *UsersService) DeleteRatelimitOverride(ctx context.Context, userID string) error {
	return s.c.Do(ctx, http.MethodDelete, "/_synapse/admin/v1/users/"+seg(userID)+"/override_ratelimit", nil, nil, nil)
}

// FindByExternalID returns the Matrix user ID linked to an ID from an SSO
// provider (for OIDC usually the sub claim). provider is the IdP ID shown in
// the m.login.sso flow of GET /_matrix/client/v3/login. No match is a not
// found error.
func (s *UsersService) FindByExternalID(ctx context.Context, provider, externalID string) (string, error) {
	var r struct {
		UserID string `json:"user_id"`
	}
	err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/auth_providers/"+seg(provider)+"/users/"+seg(externalID), nil, nil, &r)
	return r.UserID, err
}

// FindByThreepid returns the Matrix user ID bound to a third party ID. medium
// is "email" or "msisdn". No match is a not found error.
func (s *UsersService) FindByThreepid(ctx context.Context, medium, address string) (string, error) {
	var r struct {
		UserID string `json:"user_id"`
	}
	err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/threepid/"+seg(medium)+"/users/"+seg(address), nil, nil, &r)
	return r.UserID, err
}

// FetchEvent returns any event the server has, whether or not the admin is in
// its room, as raw JSON. Synapse returns the stored copy, so a redacted event
// can still carry its original content until the server prunes it. Unknown
// events are a not found error.
func (s *RoomsService) FetchEvent(ctx context.Context, eventID string) (json.RawMessage, error) {
	var r struct {
		Event json.RawMessage `json:"event"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/fetch_event/"+seg(eventID), nil, nil, &r); err != nil {
		return nil, err
	}
	return r.Event, nil
}
