package synapseadmin

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"
)

// SharedSecretRegistration is a new account for shared-secret registration.
type SharedSecretRegistration struct {
	// Username is the localpart. Synapse lowercases it.
	Username string
	Password string
	Admin    bool
	// DisplayName defaults to the username on the server.
	DisplayName string
	// UserType is an optional type such as "bot" or "support".
	UserType string
	// DeviceID is used for the new login. Empty lets Synapse pick one.
	DeviceID string
	// InhibitLogin creates the account without an access token or device.
	InhibitLogin bool
}

// RegisteredUser is the result of shared-secret registration. AccessToken
// and DeviceID are empty when InhibitLogin was set.
type RegisteredUser struct {
	UserID      string `json:"user_id"`
	HomeServer  string `json:"home_server"`
	AccessToken string `json:"access_token"`
	DeviceID    string `json:"device_id"`
}

// RegistrationMAC returns the hex HMAC-SHA1 that shared-secret registration
// expects for nonce and r: the nonce, username, password, "admin" or
// "notadmin", and the user type if set, separated by NUL bytes, keyed with
// the server's registration_shared_secret.
func RegistrationMAC(sharedSecret, nonce string, r SharedSecretRegistration) string {
	m := hmac.New(sha1.New, []byte(sharedSecret))
	m.Write([]byte(nonce))
	m.Write([]byte{0})
	m.Write([]byte(r.Username))
	m.Write([]byte{0})
	m.Write([]byte(r.Password))
	m.Write([]byte{0})
	if r.Admin {
		m.Write([]byte("admin"))
	} else {
		m.Write([]byte("notadmin"))
	}
	if r.UserType != "" {
		m.Write([]byte{0})
		m.Write([]byte(r.UserType))
	}
	return hex.EncodeToString(m.Sum(nil))
}

func (r SharedSecretRegistration) validate(sharedSecret string) error {
	switch {
	case sharedSecret == "":
		return errors.New("synapseadmin: shared secret is empty")
	case r.Username == "":
		return errors.New("synapseadmin: username is empty")
	case r.Password == "":
		return errors.New("synapseadmin: password is empty")
	// Synapse counts characters, not bytes.
	case utf8.RuneCountInString(r.Username) > 512:
		return errors.New("synapseadmin: username is longer than 512 characters")
	case utf8.RuneCountInString(r.Password) > 512:
		return errors.New("synapseadmin: password is longer than 512 characters")
	// The MAC is computed over these bytes, but JSON would replace invalid
	// UTF-8, so Synapse could never match it.
	case !utf8.ValidString(r.Username), !utf8.ValidString(r.Password), !utf8.ValidString(r.UserType):
		return errors.New("synapseadmin: username, password and user type must be valid UTF-8")
	// NUL separates the MAC fields, so Synapse rejects it in any of them.
	case strings.ContainsRune(r.Username, 0), strings.ContainsRune(r.Password, 0), strings.ContainsRune(r.UserType, 0):
		return errors.New("synapseadmin: username, password and user type must not contain NUL bytes")
	}
	return nil
}

// RegisterWithSharedSecret creates an account through
// /_synapse/admin/v1/register: it fetches a one-time nonce, signs the
// request with sharedSecret and posts it. Synapse only accepts this when
// registration_shared_secret is set, and not when Matrix Authentication
// Service is in use. The nonce expires after 60 seconds.
//
// sharedSecret must match the server's exactly; trim the newline if you read
// it from a file. Synapse keeps nonces in the main process, so on a worker
// setup both requests must reach it.
func (s *UsersService) RegisterWithSharedSecret(ctx context.Context, sharedSecret string, r SharedSecretRegistration) (*RegisteredUser, error) {
	if err := r.validate(sharedSecret); err != nil {
		return nil, err
	}
	var n struct {
		Nonce string `json:"nonce"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/register", nil, nil, &n); err != nil {
		return nil, err
	}
	if n.Nonce == "" {
		return nil, errors.New("synapseadmin: server returned no registration nonce")
	}
	body := map[string]any{
		"nonce":    n.Nonce,
		"username": r.Username,
		"password": r.Password,
		"admin":    r.Admin,
		"mac":      RegistrationMAC(sharedSecret, n.Nonce, r),
	}
	if r.DisplayName != "" {
		body["displayname"] = r.DisplayName
	}
	if r.UserType != "" {
		body["user_type"] = r.UserType
	}
	if r.DeviceID != "" {
		body["device_id"] = r.DeviceID
	}
	if r.InhibitLogin {
		body["inhibit_login"] = true
	}
	var u RegisteredUser
	if err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/register", nil, body, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// RegisterWithSharedSecret is like UsersService.RegisterWithSharedSecret
// but needs no admin access token, so it can create the first admin of a
// new server. baseURL and opts are as for New.
func RegisterWithSharedSecret(ctx context.Context, baseURL, sharedSecret string, r SharedSecretRegistration, opts ...Option) (*RegisteredUser, error) {
	c, err := newClient(baseURL, "", opts...)
	if err != nil {
		return nil, err
	}
	return c.Users.RegisterWithSharedSecret(ctx, sharedSecret, r)
}
