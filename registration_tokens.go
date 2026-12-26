package synapseadmin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// RegistrationTokensService wraps the registration token admin API. It is
// disabled on servers that delegate auth to Matrix Authentication Service.
type RegistrationTokensService struct{ c *Client }

// RegistrationToken is a token that can be used to register an account.
type RegistrationToken struct {
	Token string `json:"token"`
	// UsesAllowed is nil for unlimited uses.
	UsesAllowed *int `json:"uses_allowed"`
	Pending     int  `json:"pending"`
	Completed   int  `json:"completed"`
	// ExpiryTime is Unix milliseconds, or nil if the token never expires.
	ExpiryTime *int64 `json:"expiry_time"`
}

// List returns registration tokens. valid nil returns all tokens, true only
// usable ones, false only expired or used up ones.
func (s *RegistrationTokensService) List(ctx context.Context, valid *bool) ([]RegistrationToken, error) {
	q := url.Values{}
	if valid != nil {
		q.Set("valid", boolStr(*valid))
	}
	var r struct {
		Tokens []RegistrationToken `json:"registration_tokens"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/registration_tokens", q, nil, &r); err != nil {
		return nil, err
	}
	return r.Tokens, nil
}

// Get returns one token.
func (s *RegistrationTokensService) Get(ctx context.Context, token string) (*RegistrationToken, error) {
	var t RegistrationToken
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/registration_tokens/"+seg(token), nil, nil, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// NewRegistrationToken is the body of POST /_synapse/admin/v1/registration_tokens/new.
// Zero fields use the server defaults: a random 16 character token, unlimited
// uses and no expiry.
type NewRegistrationToken struct {
	Token       string `json:"token,omitempty"`
	UsesAllowed *int   `json:"uses_allowed,omitempty"`
	ExpiryTime  *int64 `json:"expiry_time,omitempty"`
	// Length of a generated token, 1 to 64.
	Length int `json:"length,omitempty"`
}

// Create makes a new token.
func (s *RegistrationTokensService) Create(ctx context.Context, req NewRegistrationToken) (*RegistrationToken, error) {
	var t RegistrationToken
	if err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/registration_tokens/new", nil, req, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// RegistrationTokenUpdate is the body of PUT /_synapse/admin/v1/registration_tokens/<token>.
// Unset fields are not changed; Null removes the limit.
type RegistrationTokenUpdate struct {
	UsesAllowed Nullable[int]
	ExpiryTime  Nullable[int64]
}

// MarshalJSON sends only the fields that are set.
func (u RegistrationTokenUpdate) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	u.UsesAllowed.put(m, "uses_allowed")
	u.ExpiryTime.put(m, "expiry_time")
	return json.Marshal(m)
}

// Update changes a token's allowed uses or expiry time.
func (s *RegistrationTokensService) Update(ctx context.Context, token string, update RegistrationTokenUpdate) (*RegistrationToken, error) {
	var t RegistrationToken
	if err := s.c.Do(ctx, http.MethodPut, "/_synapse/admin/v1/registration_tokens/"+seg(token), nil, update, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// Delete removes a token.
func (s *RegistrationTokensService) Delete(ctx context.Context, token string) error {
	return s.c.Do(ctx, http.MethodDelete, "/_synapse/admin/v1/registration_tokens/"+seg(token), nil, nil, nil)
}
