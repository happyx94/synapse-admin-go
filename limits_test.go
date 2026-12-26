package synapseadmin

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestNewRejectsQueryAndFragment(t *testing.T) {
	for _, u := range []string{
		"https://matrix.example.org/?x=1",
		"https://matrix.example.org?",
		"https://matrix.example.org/#top",
		"https://matrix.example.org#",
	} {
		if _, err := New(u, "tok"); err == nil {
			t.Errorf("New(%q) succeeded", u)
		}
	}
	if _, err := New("https://matrix.example.org/synapse/", "tok"); err != nil {
		t.Errorf("path prefix: %v", err)
	}
}

func TestNewErrorHidesPassword(t *testing.T) {
	for _, u := range []string{
		"ftp://admin:hunter2@matrix.example.org",
		"https://admin:hunter2@matrix.example.org/?q",
		"https://admin:hunter2@matrix.example.org:bad/",
		"admin:hunter2@matrix.example.org",
		"https://admin:hunter2@matrix.example.org",
		"https:admin:hunter2@matrix.example.org",
	} {
		_, err := New(u, "tok")
		if err == nil {
			t.Fatalf("New(%q) succeeded", u)
		}
		if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("error leaks password: %v", err)
		}
	}
}

func TestRetryAfterHTTPDate(t *testing.T) {
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	old := now
	now = func() time.Time { return fixed }
	t.Cleanup(func() { now = old })

	for v, want := range map[string]time.Duration{
		"120":                            2 * time.Minute,
		" 3 ":                            3 * time.Second,
		"0":                              0,
		"-5":                             0,
		"soon":                           0,
		"99999999999999999999":           0,
		"Fri, 02 Jan 2026 03:04:35 GMT":  30 * time.Second,
		"Fri, 02 Jan 2026 03:00:00 GMT":  0,
		"Friday, 02-Jan-26 03:05:05 GMT": time.Minute,
	} {
		if got := parseRetryAfter(v); got != want {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", v, got, want)
		}
	}

	c, _ := newTestClient(t, fakeResp{status: 503, body: "busy", headers: map[string]string{"Retry-After": "Fri, 02 Jan 2026 03:05:05 GMT"}})
	_, err := c.Server.Version(context.Background())
	var e *Error
	if !errors.As(err, &e) || e.RetryAfter != time.Minute {
		t.Errorf("503 with date: %v %+v", err, e)
	}
}

func TestErrorBodyKeepsUTF8(t *testing.T) {
	body := strings.Repeat("a", 199) + "é" + strings.Repeat("b", 50)
	c, _ := newTestClient(t,
		fakeResp{status: 502, body: body},
		fakeResp{status: 502, body: "bad \xff byte"},
	)
	ctx := context.Background()
	_, err := c.Server.Version(ctx)
	var e *Error
	if !errors.As(err, &e) || !utf8.ValidString(e.Body) || e.Body != strings.Repeat("a", 199)+"..." {
		t.Errorf("cut body = %q", e.Body)
	}
	_, err = c.Server.Version(ctx)
	if !errors.As(err, &e) || e.Body != "bad \uFFFD byte" {
		t.Errorf("invalid body = %q", e.Body)
	}
}

func TestResponseTooLarge(t *testing.T) {
	big := `{"server_version":"` + strings.Repeat("x", 100) + `"}`
	ft := &fakeTransport{t: t, resps: []fakeResp{
		{body: big},
		{status: 500, body: strings.Repeat("y", 100)},
		{body: `{"server_version":"1.0"}`},
	}}
	c, err := New("https://matrix.example.org", "tok", WithHTTPClient(&http.Client{Transport: ft}), WithMaxResponseBytes(64))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := c.Server.Version(ctx); !errors.Is(err, ErrResponseTooLarge) {
		t.Errorf("big 200: %v", err)
	}
	// An oversized error body still comes back as *Error.
	var e *Error
	if _, err := c.Server.Version(ctx); !errors.As(err, &e) || e.StatusCode != 500 || e.Body != strings.Repeat("y", 64) {
		t.Errorf("big 500: %v", err)
	}
	if v, err := c.Server.Version(ctx); err != nil || v != "1.0" {
		t.Errorf("small: %q %v", v, err)
	}

	d, _ := New("https://matrix.example.org", "tok")
	if d.maxBody != DefaultMaxResponseBytes {
		t.Errorf("default limit = %d", d.maxBody)
	}
}

func TestStartEventResign(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{}`}, fakeResp{body: `{}`})
	ctx := context.Background()
	if err := c.BackgroundUpdates.StartEventResign(ctx, EventResignOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := string(ft.reqs[0].body); got != `{"job_name":"event_resign"}` {
		t.Errorf("plain body = %s", got)
	}
	if ft.reqs[0].method != http.MethodPost {
		t.Errorf("method = %s", ft.reqs[0].method)
	}
	opts := EventResignOptions{OldKey: "ed25519:old abc", BeforeTS: 1700000000123}
	if err := c.BackgroundUpdates.StartEventResign(ctx, opts); err != nil {
		t.Fatal(err)
	}
	m := bodyMap(t, ft.reqs[1].body)
	if m["job_name"] != "event_resign" || m["old_key"] != "ed25519:old abc" || m["before_ts"] != float64(1700000000123) {
		t.Errorf("options body = %v", m)
	}
	if ft.reqs[1].uri != "/_synapse/admin/v1/background_updates/start_job" {
		t.Errorf("uri = %s", ft.reqs[1].uri)
	}
}

func TestResponseLimitBoundary(t *testing.T) {
	body := `{"server_version":"` + strings.Repeat("x", 30) + `"}` // 51 bytes
	for limit, ok := range map[int64]bool{int64(len(body)): true, int64(len(body)) - 1: false} {
		ft := &fakeTransport{t: t, resps: []fakeResp{{body: body}}}
		c, err := New("https://matrix.example.org", "tok", WithHTTPClient(&http.Client{Transport: ft}), WithMaxResponseBytes(limit))
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Server.Version(context.Background())
		if (err == nil) != ok {
			t.Errorf("limit %d: err = %v", limit, err)
		}
	}
}

func TestResponseLimitOption(t *testing.T) {
	for n, want := range map[int64]int64{0: DefaultMaxResponseBytes, -1: DefaultMaxResponseBytes, 10: 10, math.MaxInt64: math.MaxInt64 - 1} {
		c, err := New("https://matrix.example.org", "tok", WithMaxResponseBytes(n))
		if err != nil {
			t.Fatal(err)
		}
		if c.maxBody != want {
			t.Errorf("WithMaxResponseBytes(%d) = %d, want %d", n, c.maxBody, want)
		}
	}
	ft := &fakeTransport{t: t, resps: []fakeResp{{body: `{"server_version":"1.2"}`}}}
	c, _ := New("https://matrix.example.org", "tok", WithHTTPClient(&http.Client{Transport: ft}), WithMaxResponseBytes(math.MaxInt64))
	if v, err := c.Server.Version(context.Background()); err != nil || v != "1.2" {
		t.Errorf("no-limit call = %q %v", v, err)
	}
}

func TestRetryAfterMsOverflow(t *testing.T) {
	c, _ := newTestClient(t, fakeResp{status: 429, body: `{"errcode":"M_LIMIT_EXCEEDED","retry_after_ms":9223372036854775807}`})
	_, err := c.Server.Version(context.Background())
	var e *Error
	if !errors.As(err, &e) || e.RetryAfter < 0 {
		t.Errorf("overflow: %+v", e)
	}
}

func TestTruncateUTF8Binary(t *testing.T) {
	s := "ab" + strings.Repeat("\x80", 300)
	if got := truncateUTF8(s, 200); len(got) < 200-(utf8.UTFMax-1) {
		t.Errorf("truncateUTF8 dropped too much: %d bytes", len(got))
	}
	c, _ := newTestClient(t, fakeResp{status: 502, body: strings.Repeat("\xff", 300)})
	_, err := c.Server.Version(context.Background())
	var e *Error
	if !errors.As(err, &e) || !utf8.ValidString(e.Body) || len(e.Body) > 203 || e.Body == "..." {
		t.Errorf("binary body = %q", e.Body)
	}
}

func TestDoPathWithQuery(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{}`})
	q := map[string][]string{"limit": {"5"}}
	if err := c.Do(context.Background(), http.MethodGet, "/_synapse/admin/v1/event_reports?dir=b", q, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v1/event_reports?dir=b&limit=5" {
		t.Errorf("uri = %s", got)
	}
}
