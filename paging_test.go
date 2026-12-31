package synapseadmin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// offsetMediaServer pages a user's media by offset, the way Synapse does, and
// lets media be deleted, so the effect of deleting while paging can be seen.
type offsetMediaServer struct {
	mu  sync.Mutex
	ids []string
}

func (s *offsetMediaServer) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply := func(v any) (*http.Response, error) {
		b, _ := json.Marshal(v)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(b))), Request: r}, nil
	}
	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/media"):
		from, _ := strconv.Atoi(r.URL.Query().Get("from"))
		limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
		if err != nil || limit <= 0 {
			limit = 100
		}
		end := min(from+limit, len(s.ids))
		page := map[string]any{"media": []map[string]any{}, "total": len(s.ids)}
		var media []map[string]any
		for _, id := range s.ids[min(from, end):end] {
			media = append(media, map[string]any{"media_id": id})
		}
		if media != nil {
			page["media"] = media
		}
		if end < len(s.ids) {
			page["next_token"] = end
		}
		return reply(page)
	case r.Method == http.MethodDelete:
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		s.ids = slices.DeleteFunc(s.ids, func(x string) bool { return x == id })
		return reply(map[string]any{"deleted_media": []string{id}, "total": 1})
	}
	return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"errcode":"M_NOT_FOUND"}`)), Request: r}, nil
}

func newOffsetMediaClient(t *testing.T) (*Client, *offsetMediaServer) {
	t.Helper()
	s := &offsetMediaServer{ids: []string{"m0", "m1", "m2", "m3", "m4"}}
	c, err := New("https://matrix.example.org", "secret-token", WithHTTPClient(&http.Client{Transport: s}))
	if err != nil {
		t.Fatal(err)
	}
	return c, s
}

// Deleting inside the loop shifts the offsets of later pages, so items are
// skipped. This is the behaviour the AllMedia doc comment warns about.
func TestAllMediaDeleteWhileIteratingSkips(t *testing.T) {
	ctx := context.Background()
	c, s := newOffsetMediaClient(t)
	for m, err := range c.Users.AllMedia(ctx, "@u:example.org", &ListUserMediaOptions{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Media.Delete(ctx, "example.org", m.MediaID); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"m2", "m3"}; !slices.Equal(s.ids, want) {
		t.Fatalf("left %v, want %v skipped", s.ids, want)
	}
}

// Collecting first, then deleting, reaches every item.
func TestAllMediaCollectThenDelete(t *testing.T) {
	ctx := context.Background()
	c, s := newOffsetMediaClient(t)
	var ids []string
	for m, err := range c.Users.AllMedia(ctx, "@u:example.org", &ListUserMediaOptions{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.MediaID)
	}
	for _, id := range ids {
		if _, err := c.Media.Delete(ctx, "example.org", id); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.ids) != 0 {
		t.Fatalf("left %v, want none", s.ids)
	}
}
