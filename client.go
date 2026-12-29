package synapseadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
)

const defaultUserAgent = "synapse-admin-go"

// DefaultMaxResponseBytes is the largest response body the client reads
// unless WithMaxResponseBytes says otherwise.
const DefaultMaxResponseBytes = 32 << 20

// ErrResponseTooLarge is returned when a response body is bigger than the
// client's limit. Raise the limit with WithMaxResponseBytes.
var ErrResponseTooLarge = errors.New("synapseadmin: response body too large")

// Client talks to the Synapse admin API. It is safe for concurrent use.
type Client struct {
	base      *url.URL
	token     string
	http      *http.Client
	userAgent string
	maxBody   int64

	Users              *UsersService
	Rooms              *RoomsService
	Media              *MediaService
	RegistrationTokens *RegistrationTokensService
	BackgroundUpdates  *BackgroundUpdatesService
	Server             *ServerService
	EventReports       *EventReportsService
	UserReports        *UserReportsService
	Federation         *FederationService
	Statistics         *StatisticsService
	ScheduledTasks     *ScheduledTasksService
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

// WithMaxResponseBytes sets the largest response body the client will read.
// Bigger responses fail with ErrResponseTooLarge instead of being cut off.
// Values below 1 keep the default of DefaultMaxResponseBytes.
func WithMaxResponseBytes(n int64) Option {
	return func(c *Client) {
		if n > 0 {
			// Keep room for the one extra byte read to detect overflow.
			c.maxBody = min(n, math.MaxInt64-1)
		}
	}
}

// New returns a client for the homeserver at baseURL (for example
// "https://matrix.example.org") that authenticates with the access token of a
// server admin.
func New(baseURL, accessToken string, opts ...Option) (*Client, error) {
	if accessToken == "" {
		return nil, errors.New("synapseadmin: access token is empty")
	}
	return newClient(baseURL, accessToken, opts...)
}

// newClient builds a Client. An empty token sends no Authorization header,
// which only the shared-secret registration endpoint accepts.
func newClient(baseURL, accessToken string, opts ...Option) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil {
		// The parse error repeats parts of the input, which may hold a password.
		return nil, errors.New("synapseadmin: invalid base URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		// Only the scheme: without "//" the rest, password included, lands in Opaque.
		return nil, fmt.Errorf("synapseadmin: base URL must be http or https, got scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return nil, errors.New("synapseadmin: base URL has no host")
	}
	if u.User != nil {
		return nil, errors.New("synapseadmin: base URL must not contain a username or password")
	}
	// u.Fragment is empty for a bare trailing "#", hence the string check.
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(baseURL, "#") {
		return nil, fmt.Errorf("synapseadmin: base URL must not have a query or fragment: %q", u.Redacted())
	}
	c := &Client{base: u, token: accessToken, http: http.DefaultClient, userAgent: defaultUserAgent, maxBody: DefaultMaxResponseBytes}
	for _, o := range opts {
		o(c)
	}
	c.Users = &UsersService{c}
	c.Rooms = &RoomsService{c}
	c.Media = &MediaService{c}
	c.RegistrationTokens = &RegistrationTokensService{c}
	c.BackgroundUpdates = &BackgroundUpdatesService{c}
	c.Server = &ServerService{c}
	c.EventReports = &EventReportsService{c}
	c.UserReports = &UserReportsService{c}
	c.Federation = &FederationService{c}
	c.Statistics = &StatisticsService{c}
	c.ScheduledTasks = &ScheduledTasksService{c}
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
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		full += sep + query.Encode()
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
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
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

	data, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBody+1))
	if err != nil {
		return resp.StatusCode, fmt.Errorf("synapseadmin: read response: %w", err)
	}
	tooLarge := int64(len(data)) > c.maxBody
	if tooLarge {
		data = data[:c.maxBody]
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, newError(resp, data)
	}
	if tooLarge {
		return resp.StatusCode, fmt.Errorf("%w: %s %s is over %d bytes", ErrResponseTooLarge, method, path, c.maxBody)
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return resp.StatusCode, nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return resp.StatusCode, fmt.Errorf("synapseadmin: decode %s %s: %w", method, path, err)
	}
	return resp.StatusCode, nil
}
