package synapseadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const defaultUserAgent = "synapse-admin-go"

// Client talks to the Synapse admin API. It is safe for concurrent use.
type Client struct {
	base      *url.URL
	token     string
	http      *http.Client
	userAgent string

	Users              *UsersService
	Rooms              *RoomsService
	Media              *MediaService
	RegistrationTokens *RegistrationTokensService
	BackgroundUpdates  *BackgroundUpdatesService
	Server             *ServerService
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient sets the HTTP client used for requests. The default is
// http.DefaultClient.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.http = hc
		}
	}
}

// WithUserAgent sets the User-Agent header sent with every request.
func WithUserAgent(ua string) Option {
	return func(c *Client) { c.userAgent = ua }
}

// New returns a client for the homeserver at baseURL (for example
// "https://matrix.example.org") that authenticates with the access token of a
// server admin.
func New(baseURL, accessToken string, opts ...Option) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil {
		return nil, fmt.Errorf("synapseadmin: invalid base URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("synapseadmin: base URL must be http or https, got %q", baseURL)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("synapseadmin: base URL has no host: %q", baseURL)
	}
	if accessToken == "" {
		return nil, errors.New("synapseadmin: access token is empty")
	}
	c := &Client{base: u, token: accessToken, http: http.DefaultClient, userAgent: defaultUserAgent}
	for _, o := range opts {
		o(c)
	}
	c.Users = &UsersService{c}
	c.Rooms = &RoomsService{c}
	c.Media = &MediaService{c}
	c.RegistrationTokens = &RegistrationTokensService{c}
	c.BackgroundUpdates = &BackgroundUpdatesService{c}
	c.Server = &ServerService{c}
	return c, nil
}

// seg escapes one path segment. User IDs, room IDs and aliases contain
// characters like '#' and '/' that must not reach the router unescaped.
func seg(s string) string { return url.PathEscape(s) }

// Do sends a request to an admin API path (for example
// "/_synapse/admin/v1/server_version") and decodes the JSON response into out.
// Use it for endpoints this package does not wrap yet. Path segments must
// already be escaped. body is encoded as JSON when non-nil; out may be nil.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	_, err := c.do(ctx, method, path, query, body, out)
	return err
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any) (int, error) {
	if !strings.HasPrefix(path, "/") {
		return 0, fmt.Errorf("synapseadmin: path must start with '/': %q", path)
	}
	full := c.base.String() + path
	if len(query) > 0 {
		full += "?" + query.Encode()
	}

	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, fmt.Errorf("synapseadmin: encode request: %w", err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, full, rd)
	if err != nil {
		return 0, fmt.Errorf("synapseadmin: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return resp.StatusCode, fmt.Errorf("synapseadmin: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, newError(resp, data)
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return resp.StatusCode, nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return resp.StatusCode, fmt.Errorf("synapseadmin: decode %s %s: %w", method, path, err)
	}
	return resp.StatusCode, nil
}
