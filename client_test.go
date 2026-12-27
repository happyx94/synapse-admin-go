package synapseadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// fakeTransport answers requests from a list of canned responses, in order,
// and records what was sent. Tests never open a socket.
type fakeTransport struct {
	t     *testing.T
	resps []fakeResp
	reqs  []*recorded
}

type fakeResp struct {
	status  int
	body    string
	file    string
	headers map[string]string
}

type recorded struct {
	method string
	uri    string // escaped path plus query, as sent
	header http.Header
	body   []byte
}

func (f *fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	var b []byte
	if r.Body != nil {
		b, _ = io.ReadAll(r.Body)
	}
	f.reqs = append(f.reqs, &recorded{method: r.Method, uri: r.URL.RequestURI(), header: r.Header.Clone(), body: b})
	if len(f.resps) == 0 {
		f.t.Fatalf("unexpected request %s %s", r.Method, r.URL.RequestURI())
	}
	fr := f.resps[0]
	f.resps = f.resps[1:]
	body := fr.body
	if fr.file != "" {
		data, err := os.ReadFile("testdata/" + fr.file)
		if err != nil {
			f.t.Fatal(err)
		}
		body = string(data)
	}
	if fr.status == 0 {
		fr.status = 200
	}
	h := http.Header{"Content-Type": {"application/json"}}
	for k, v := range fr.headers {
		h.Set(k, v)
	}
	return &http.Response{StatusCode: fr.status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func newTestClient(t *testing.T, resps ...fakeResp) (*Client, *fakeTransport) {
	t.Helper()
	ft := &fakeTransport{t: t, resps: resps}
	c, err := New("https://matrix.example.org/", "secret-token", WithHTTPClient(&http.Client{Transport: ft}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if len(ft.resps) != 0 {
			t.Errorf("%d canned responses not used", len(ft.resps))
		}
	})
	return c, ft
}

func bodyMap(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("body %q: %v", b, err)
	}
	return m
}

func TestNewValidates(t *testing.T) {
	for _, tc := range []struct{ url, token string }{
		{"", "x"},
		{"matrix.example.org", "x"},
		{"ftp://matrix.example.org", "x"},
		{"https://", "x"},
		{"https://matrix.example.org", ""},
	} {
		if _, err := New(tc.url, tc.token); err == nil {
			t.Errorf("New(%q, %q) succeeded", tc.url, tc.token)
		}
	}
}

func TestUsersGet(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{file: "user.json"})
	u, err := c.Users.Get(context.Background(), "@alice:example.org")
	if err != nil {
		t.Fatal(err)
	}
	r := ft.reqs[0]
	if r.method != "GET" || r.uri != "/_synapse/admin/v2/users/@alice:example.org" {
		t.Errorf("request = %s %s", r.method, r.uri)
	}
	if got := r.header.Get("Authorization"); got != "Bearer secret-token" {
		t.Errorf("Authorization = %q", got)
	}
	if u.Name != "@alice:example.org" || u.DisplayName != "Alice" || u.AvatarURL != "" || u.UserType != "" {
		t.Errorf("user = %+v", u)
	}
	if len(u.Threepids) != 1 || u.Threepids[0].Address != "alice@example.org" {
		t.Errorf("threepids = %+v", u.Threepids)
	}
	if len(u.ExternalIDs) != 1 || u.ExternalIDs[0].AuthProvider != "oidc-example" {
		t.Errorf("external ids = %+v", u.ExternalIDs)
	}
	if u.LastSeenTS != 1732919539393 {
		t.Errorf("last_seen_ts = %d", u.LastSeenTS)
	}
}

func TestPathEscaping(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"room_id":"!aaa:example.org"}`},
		fakeResp{body: `{}`},
	)
	ctx := context.Background()
	if _, err := c.Rooms.JoinUser(ctx, "#general:example.org", "@bob:example.org"); err != nil {
		t.Fatal(err)
	}
	if err := c.Users.DeleteDevice(ctx, "@bob:example.org", "AB/CD"); err != nil {
		t.Fatal(err)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v1/join/%23general:example.org" {
		t.Errorf("join uri = %s", got)
	}
	if got := ft.reqs[1].uri; got != "/_synapse/admin/v2/users/@bob:example.org/devices/AB%2FCD" {
		t.Errorf("device uri = %s", got)
	}
}

func TestUsersAllPaginates(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{file: "users_page1.json"}, fakeResp{file: "users_page2.json"})
	guests := false
	var names []string
	for u, err := range c.Users.All(context.Background(), &ListUsersOptions{Limit: 2, Guests: &guests, NotUserTypes: []string{"bot", ""}}) {
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, u.Name)
	}
	if strings.Join(names, ",") != "@alice:example.org,@bob:example.org,@carol:example.org" {
		t.Errorf("names = %v", names)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v2/users?guests=false&limit=2&not_user_type=bot&not_user_type=" {
		t.Errorf("page 1 uri = %s", got)
	}
	if got := ft.reqs[1].uri; !strings.Contains(got, "from=2") {
		t.Errorf("page 2 uri = %s", got)
	}
}

func TestUsersAllStopsEarly(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{file: "users_page1.json"})
	for range c.Users.All(context.Background(), nil) {
		break
	}
	if len(ft.reqs) != 1 {
		t.Errorf("requests = %d, want 1", len(ft.reqs))
	}
}

func TestUsersAllYieldsError(t *testing.T) {
	c, _ := newTestClient(t, fakeResp{file: "users_page1.json"}, fakeResp{status: 500, body: `{"errcode":"M_UNKNOWN","error":"boom"}`})
	var n int
	var gotErr error
	for _, err := range c.Users.All(context.Background(), nil) {
		if err != nil {
			gotErr = err
			break
		}
		n++
	}
	if n != 2 || !HasErrCode(gotErr, ErrCodeUnknown) {
		t.Errorf("n = %d, err = %v", n, gotErr)
	}
}

func TestRoomsAllNumericToken(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{file: "rooms_page1.json"}, fakeResp{file: "rooms_page2.json"})
	var rooms []Room
	for r, err := range c.Rooms.All(context.Background(), &ListRoomsOptions{OrderBy: "joined_members"}) {
		if err != nil {
			t.Fatal(err)
		}
		rooms = append(rooms, r)
	}
	if len(rooms) != 2 || rooms[1].RoomType != "m.space" || rooms[1].Encryption != "m.megolm.v1.aes-sha2" || rooms[0].CanonicalAlias != "#general:example.org" {
		t.Errorf("rooms = %+v", rooms)
	}
	if got := ft.reqs[1].uri; got != "/_synapse/admin/v1/rooms?from=1&order_by=joined_members" {
		t.Errorf("page 2 uri = %s", got)
	}
}

func TestRoomsGet(t *testing.T) {
	c, _ := newTestClient(t, fakeResp{file: "room_details.json"})
	r, err := c.Rooms.Get(context.Background(), "!aaa:example.org")
	if err != nil {
		t.Fatal(err)
	}
	if r.Topic != "Anything goes" || r.JoinedLocalDevices != 14 || r.Name != "General" || r.ReplacementRoom != "" {
		t.Errorf("room = %+v", r)
	}
}

func TestRoomsDeleteAndStatus(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{"delete_id":"dEl123"}`}, fakeResp{file: "delete_status.json"})
	ctx := context.Background()
	no := false
	id, err := c.Rooms.Delete(ctx, "!aaa:example.org", DeleteRoomRequest{Block: true, Message: "closed", Purge: &no})
	if err != nil || id != "dEl123" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	m := bodyMap(t, ft.reqs[0].body)
	if m["purge"] != false || m["block"] != true || m["message"] != "closed" {
		t.Errorf("body = %v", m)
	}
	if _, ok := m["new_room_user_id"]; ok {
		t.Errorf("empty new_room_user_id was sent: %v", m)
	}
	if b, _ := json.Marshal(DeleteRoomRequest{}); strings.Contains(string(b), "purge") {
		t.Errorf("nil Purge was sent: %s", b)
	}
	st, err := c.Rooms.DeleteStatus(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Done() || st.DeleteID != "dEl123" || st.RoomID != "!aaa:example.org" || st.ShutdownRoom.NewRoomID != "!new:example.org" || len(st.ShutdownRoom.KickedUsers) != 1 {
		t.Errorf("status = %+v", st)
	}
	if got := ft.reqs[1].uri; got != "/_synapse/admin/v2/rooms/delete_status/dEl123" {
		t.Errorf("status uri = %s", got)
	}
}

func TestUsersPut(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{status: 201, file: "user.json"}, fakeResp{status: 200, file: "user.json"})
	ctx := context.Background()
	pw, admin := "hunter2", false
	_, created, err := c.Users.Put(ctx, "@alice:example.org", UserUpdate{Password: &pw, Admin: &admin, UserType: Null[string]()})
	if err != nil || !created {
		t.Fatalf("created = %v, err = %v", created, err)
	}
	m := bodyMap(t, ft.reqs[0].body)
	if len(m) != 3 || m["password"] != "hunter2" || m["admin"] != false {
		t.Errorf("body = %v", m)
	}
	if v, ok := m["user_type"]; !ok || v != nil {
		t.Errorf("user_type = %v (present %v), want null", v, ok)
	}
	empty := []Threepid{}
	_, created, err = c.Users.Put(ctx, "@alice:example.org", UserUpdate{Threepids: &empty})
	if err != nil || created {
		t.Fatalf("created = %v, err = %v", created, err)
	}
	if got := string(ft.reqs[1].body); got != `{"threepids":[]}` {
		t.Errorf("body = %s", got)
	}
}

func TestUsernameAvailable(t *testing.T) {
	c, _ := newTestClient(t,
		fakeResp{body: `{"available":true}`},
		fakeResp{status: 400, body: `{"errcode":"M_USER_IN_USE","error":"User ID already taken."}`},
		fakeResp{status: 400, body: `{"errcode":"M_INVALID_USERNAME","error":"bad"}`},
	)
	ctx := context.Background()
	if ok, err := c.Users.UsernameAvailable(ctx, "dave"); !ok || err != nil {
		t.Errorf("free: %v %v", ok, err)
	}
	if ok, err := c.Users.UsernameAvailable(ctx, "alice"); ok || err != nil {
		t.Errorf("taken: %v %v", ok, err)
	}
	if ok, err := c.Users.UsernameAvailable(ctx, "BAD NAME"); ok || !HasErrCode(err, ErrCodeInvalidUsername) {
		t.Errorf("invalid: %v %v", ok, err)
	}
}

func TestErrors(t *testing.T) {
	c, _ := newTestClient(t,
		fakeResp{status: 404, body: `{"errcode":"M_NOT_FOUND","error":"User not found"}`},
		fakeResp{status: 429, body: `{"errcode":"M_LIMIT_EXCEEDED","error":"Too Many Requests","retry_after_ms":2500}`},
		fakeResp{status: 429, body: `{"errcode":"M_LIMIT_EXCEEDED"}`, headers: map[string]string{"Retry-After": "7"}},
		fakeResp{status: 502, body: `<html>Bad Gateway</html>`},
		fakeResp{status: 403, body: `{"errcode":"M_FORBIDDEN","error":"You are not a server admin"}`},
	)
	ctx := context.Background()

	_, err := c.Users.Get(ctx, "@nobody:example.org")
	if !IsNotFound(err) || !errors.Is(err, &Error{ErrCode: ErrCodeNotFound}) || !errors.Is(err, &Error{StatusCode: 404}) {
		t.Errorf("404: %v", err)
	}
	if err.Error() != "synapseadmin: 404 M_NOT_FOUND: User not found" {
		t.Errorf("message = %q", err.Error())
	}

	_, err = c.Server.Version(ctx)
	var e *Error
	if !errors.As(err, &e) || !IsRateLimited(err) || e.RetryAfter != 2500*time.Millisecond {
		t.Errorf("429 body: %v %+v", err, e)
	}
	_, err = c.Server.Version(ctx)
	if !errors.As(err, &e) || e.RetryAfter != 7*time.Second {
		t.Errorf("429 header: %+v", e)
	}

	_, err = c.Server.Version(ctx)
	if !errors.As(err, &e) || e.StatusCode != 502 || e.ErrCode != "" || e.Body != "<html>Bad Gateway</html>" {
		t.Errorf("502: %+v", e)
	}

	_, err = c.Server.Version(ctx)
	if !IsForbidden(err) || IsNotFound(err) {
		t.Errorf("403: %v", err)
	}
}

func TestRegistrationTokens(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{file: "registration_tokens.json"},
		fakeResp{body: `{"token":"defg","uses_allowed":1,"pending":0,"completed":0,"expiry_time":null}`},
		fakeResp{body: `{"token":"defg","uses_allowed":null,"pending":0,"completed":0,"expiry_time":4781243146000}`},
		fakeResp{body: `{}`},
	)
	ctx := context.Background()
	valid := true
	toks, err := c.RegistrationTokens.List(ctx, &valid)
	if err != nil {
		t.Fatal(err)
	}
	if len(toks) != 2 || *toks[0].UsesAllowed != 3 || toks[0].ExpiryTime != nil || toks[1].UsesAllowed != nil || *toks[1].ExpiryTime != 1625394937000 {
		t.Errorf("tokens = %+v", toks)
	}
	if ft.reqs[0].uri != "/_synapse/admin/v1/registration_tokens?valid=true" {
		t.Errorf("uri = %s", ft.reqs[0].uri)
	}

	one := 1
	if _, err := c.RegistrationTokens.Create(ctx, NewRegistrationToken{Token: "defg", UsesAllowed: &one}); err != nil {
		t.Fatal(err)
	}
	if got := string(ft.reqs[1].body); got != `{"token":"defg","uses_allowed":1}` {
		t.Errorf("create body = %s", got)
	}

	tok, err := c.RegistrationTokens.Update(ctx, "defg", RegistrationTokenUpdate{UsesAllowed: Null[int](), ExpiryTime: Value[int64](4781243146000)})
	if err != nil || tok.UsesAllowed != nil {
		t.Fatalf("update: %+v %v", tok, err)
	}
	if got := string(ft.reqs[2].body); got != `{"expiry_time":4781243146000,"uses_allowed":null}` {
		t.Errorf("update body = %s", got)
	}
	if err := c.RegistrationTokens.Delete(ctx, "defg"); err != nil {
		t.Fatal(err)
	}
	if ft.reqs[3].method != "DELETE" {
		t.Errorf("method = %s", ft.reqs[3].method)
	}
}

func TestMedia(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{file: "media_info.json"},
		fakeResp{body: `{}`},
		fakeResp{body: `{"num_quarantined":10}`},
		fakeResp{body: `{"deleted_media":["abcdefghijklmnop"],"total":1}`},
		fakeResp{body: `{"deleted":4}`},
	)
	ctx := context.Background()
	srv, id, err := ParseMXC("mxc://example.org/abcdefghijklmnop")
	if err != nil {
		t.Fatal(err)
	}
	info, err := c.Media.Info(ctx, srv, id)
	if err != nil {
		t.Fatal(err)
	}
	if info.MediaLength != 67 || info.QuarantinedBy != "" || !info.Authenticated || info.SafeFromQuarantine {
		t.Errorf("info = %+v", info)
	}
	if err := c.Media.Quarantine(ctx, srv, id); err != nil {
		t.Fatal(err)
	}
	if ft.reqs[1].uri != "/_synapse/admin/v1/media/quarantine/example.org/abcdefghijklmnop" || string(ft.reqs[1].body) != "{}" {
		t.Errorf("quarantine = %s %s", ft.reqs[1].uri, ft.reqs[1].body)
	}
	if n, err := c.Media.QuarantineRoom(ctx, "!aaa:example.org"); n != 10 || err != nil {
		t.Errorf("room quarantine = %d %v", n, err)
	}
	keep := false
	d, err := c.Media.DeleteBefore(ctx, DeleteBeforeOptions{BeforeTS: 1700000000000, SizeGT: 1024, KeepProfiles: &keep})
	if err != nil || d.Total != 1 {
		t.Fatalf("delete = %+v %v", d, err)
	}
	if ft.reqs[3].uri != "/_synapse/admin/v1/media/delete?before_ts=1700000000000&keep_profiles=false&size_gt=1024" {
		t.Errorf("delete uri = %s", ft.reqs[3].uri)
	}
	if n, err := c.Media.PurgeRemoteCache(ctx, 1700000000000); n != 4 || err != nil {
		t.Errorf("purge = %d %v", n, err)
	}
	if _, err := c.Media.DeleteBefore(ctx, DeleteBeforeOptions{}); err == nil {
		t.Error("DeleteBefore without BeforeTS succeeded")
	}
}

func TestParseMXC(t *testing.T) {
	for _, bad := range []string{"", "https://example.org/x", "mxc://", "mxc://example.org", "mxc://example.org/", "mxc:///abc", "mxc://example.org/a/b"} {
		if _, _, err := ParseMXC(bad); err == nil {
			t.Errorf("ParseMXC(%q) succeeded", bad)
		}
	}
}

func TestBackgroundUpdates(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{file: "background_updates_status.json"}, fakeResp{body: `{"enabled":false}`}, fakeResp{body: `{}`})
	ctx := context.Background()
	st, err := c.BackgroundUpdates.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Enabled || st.CurrentUpdates["master"].Name != "event_search_index" || st.CurrentUpdates["master"].AverageItemsPerMs != 2.2 {
		t.Errorf("status = %+v", st)
	}
	if on, err := c.BackgroundUpdates.SetEnabled(ctx, false); on || err != nil {
		t.Errorf("SetEnabled = %v %v", on, err)
	}
	if err := c.BackgroundUpdates.StartJob(ctx, JobRegenerateDirectory); err != nil {
		t.Fatal(err)
	}
	if got := string(ft.reqs[2].body); got != `{"job_name":"regenerate_directory"}` {
		t.Errorf("start_job body = %s", got)
	}
}

func TestPageToken(t *testing.T) {
	for in, want := range map[string]PageToken{`"100"`: "100", `100`: "100", `null`: "", `"s123_4"`: "s123_4"} {
		var p PageToken
		if err := json.Unmarshal([]byte(in), &p); err != nil || p != want {
			t.Errorf("%s -> %q, %v", in, p, err)
		}
	}
	var p PageToken
	if err := json.Unmarshal([]byte(`{}`), &p); err == nil {
		t.Error("object accepted as token")
	}
}

func TestDoRejectsRelativePath(t *testing.T) {
	c, _ := newTestClient(t)
	if err := c.Do(context.Background(), "GET", "_synapse/admin/v1/server_version", nil, nil, nil); err == nil {
		t.Error("relative path accepted")
	}
}

func TestContextCanceled(t *testing.T) {
	c, _ := newTestClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Server.Version(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

func TestBaseURLWithPathPrefix(t *testing.T) {
	ft := &fakeTransport{t: t, resps: []fakeResp{{body: `{"server_version":"1.120.0"}`}}}
	c, err := New("https://example.org/matrix/", "tok", WithHTTPClient(&http.Client{Transport: ft}), WithUserAgent("test-agent"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := c.Server.Version(context.Background())
	if err != nil || v != "1.120.0" {
		t.Fatalf("version = %q %v", v, err)
	}
	if ft.reqs[0].uri != "/matrix/_synapse/admin/v1/server_version" || ft.reqs[0].header.Get("User-Agent") != "test-agent" {
		t.Errorf("req = %s %v", ft.reqs[0].uri, ft.reqs[0].header)
	}
	if !bytes.Equal(ft.reqs[0].body, nil) {
		t.Errorf("GET sent a body: %q", ft.reqs[0].body)
	}
}

func TestRoomsPurgeHistory(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"purge_id":"pUrGe1"}`},
		fakeResp{body: `{"purge_id":"pUrGe2"}`},
		fakeResp{body: `{"status":"active"}`},
		fakeResp{body: `{"status":"failed","error":"boom"}`},
		fakeResp{status: 404, body: `{"errcode":"M_NOT_FOUND","error":"purge id 'x' not found"}`},
	)
	ctx := context.Background()
	id, err := c.Rooms.PurgeHistory(ctx, "!aaa:example.org", PurgeHistoryRequest{PurgeUpToTS: 1700000000000, DeleteLocalEvents: true})
	if err != nil || id != "pUrGe1" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if r := ft.reqs[0]; r.method != "POST" || r.uri != "/_synapse/admin/v1/purge_history/%21aaa:example.org" {
		t.Errorf("request = %s %s", r.method, r.uri)
	}
	m := bodyMap(t, ft.reqs[0].body)
	if m["purge_up_to_ts"] != float64(1700000000000) || m["delete_local_events"] != true || len(m) != 2 {
		t.Errorf("body = %v", m)
	}
	if _, err := c.Rooms.PurgeHistory(ctx, "!aaa:example.org", PurgeHistoryRequest{PurgeUpToEventID: "$ev/1"}); err != nil {
		t.Fatal(err)
	}
	m = bodyMap(t, ft.reqs[1].body)
	if m["purge_up_to_event_id"] != "$ev/1" || len(m) != 1 {
		t.Errorf("event body = %v", m)
	}

	st, err := c.Rooms.PurgeHistoryStatus(ctx, "pUrGe1")
	if err != nil || st.Done() || st.Status != PurgeStatusActive {
		t.Fatalf("active status = %+v %v", st, err)
	}
	if got := ft.reqs[2].uri; got != "/_synapse/admin/v1/purge_history_status/pUrGe1" {
		t.Errorf("status uri = %s", got)
	}
	st, err = c.Rooms.PurgeHistoryStatus(ctx, "pUrGe2")
	if err != nil || !st.Done() || st.Status != PurgeStatusFailed || st.Error != "boom" {
		t.Fatalf("failed status = %+v %v", st, err)
	}
	if _, err := c.Rooms.PurgeHistoryStatus(ctx, "x"); !IsNotFound(err) {
		t.Errorf("unknown purge err = %v", err)
	}
}

func TestRoomsPurgeHistoryNeedsOneCutoff(t *testing.T) {
	c, _ := newTestClient(t)
	ctx := context.Background()
	for _, req := range []PurgeHistoryRequest{
		{},
		{DeleteLocalEvents: true},
		{PurgeUpToTS: -5},
		{PurgeUpToEventID: "$ev", PurgeUpToTS: 1700000000000},
	} {
		if _, err := c.Rooms.PurgeHistory(ctx, "!aaa:example.org", req); err == nil {
			t.Errorf("%+v: no error", req)
		}
	}
}

func TestRoomsJoinUserVia(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{"room_id":"!r:example.org"}`}, fakeResp{body: `{"room_id":"!r:example.org"}`})
	ctx := context.Background()
	if _, err := c.Rooms.JoinUser(ctx, "!r:example.org", "@bob:example.org", "a.example", "", "b.example"); err != nil {
		t.Fatal(err)
	}
	if r := ft.reqs[0]; r.method != "POST" || r.uri != "/_synapse/admin/v1/join/%21r:example.org?server_name=a.example&server_name=b.example" || string(r.body) != `{"user_id":"@bob:example.org"}` {
		t.Errorf("request = %s %s %s", r.method, r.uri, r.body)
	}
	if _, err := c.Rooms.JoinUser(ctx, "!r:example.org", "@bob:example.org"); err != nil {
		t.Fatal(err)
	}
	if r := ft.reqs[1]; r.uri != "/_synapse/admin/v1/join/%21r:example.org" {
		t.Errorf("no via: uri = %s", r.uri)
	}
}
