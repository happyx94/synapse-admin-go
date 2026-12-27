package synapseadmin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

const eventReportsPage1 = `{"event_reports":[
 {"event_id":"$a","id":7,"reason":"spam","score":-100,"received_ts":1700000000002,
  "canonical_alias":"#lobby:example.org","room_id":"!r1:example.org","name":"Lobby",
  "sender":"@bad:example.org","user_id":"@alice:example.org"},
 {"event_id":"$b","id":6,"reason":null,"score":null,"received_ts":1700000000001,
  "canonical_alias":null,"room_id":"!r2:example.org","name":null,
  "sender":null,"user_id":"@bob:example.org"}
],"next_token":2,"total":3}`

const eventReportsPage2 = `{"event_reports":[
 {"event_id":"$c","id":5,"reason":{"odd":true},"score":"-50","received_ts":1700000000000,
  "canonical_alias":null,"room_id":"!r1:example.org","name":"Lobby",
  "sender":"@bad:example.org","user_id":"@carol:example.org"}
],"total":3}`

func TestEventReportsList(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: eventReportsPage1})
	l, err := c.EventReports.List(context.Background(), &ListEventReportsOptions{
		From: "4", Limit: 2, Dir: "f", UserID: "alice", RoomID: "!r1", EventSender: "@bad:example.org",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "/_synapse/admin/v1/event_reports?dir=f&event_sender_user_id=%40bad%3Aexample.org&from=4&limit=2&room_id=%21r1&user_id=alice"
	if got := ft.reqs[0].uri; got != want {
		t.Errorf("uri = %s", got)
	}
	if l.Total != 3 || l.NextToken != "2" || len(l.Reports) != 2 {
		t.Fatalf("page = %+v", l)
	}
	a := l.Reports[0]
	if a.ID != 7 || a.ReceivedTS != 1700000000002 || a.RoomID != "!r1:example.org" || a.Name != "Lobby" ||
		a.CanonicalAlias != "#lobby:example.org" || a.EventID != "$a" || a.UserID != "@alice:example.org" ||
		a.Sender != "@bad:example.org" || a.Reason != "spam" || a.Score == nil || *a.Score != -100 {
		t.Errorf("first = %+v", a)
	}
	b := l.Reports[1]
	if b.Reason != "" || b.Score != nil || b.Name != "" || b.CanonicalAlias != "" || b.Sender != "" {
		t.Errorf("nulls = %+v", b)
	}
}

func TestEventReportsListNilOptions(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{"event_reports":[],"total":0}`})
	l, err := c.EventReports.List(context.Background(), nil)
	if err != nil || l.Total != 0 || len(l.Reports) != 0 || l.NextToken != "" {
		t.Fatalf("%+v %v", l, err)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v1/event_reports" {
		t.Errorf("uri = %s", got)
	}
}

func TestEventReportsAll(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: eventReportsPage1}, fakeResp{body: eventReportsPage2})
	var ids []int64
	for r, err := range c.EventReports.All(context.Background(), &ListEventReportsOptions{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.ID)
		if r.ID == 5 && (r.Reason != "" || r.Score != nil) {
			t.Errorf("wrong-typed reason/score kept: %+v", r)
		}
	}
	if len(ids) != 3 || ids[0] != 7 || ids[2] != 5 {
		t.Errorf("ids = %v", ids)
	}
	if got := ft.reqs[1].uri; got != "/_synapse/admin/v1/event_reports?from=2&limit=2" {
		t.Errorf("second page uri = %s", got)
	}
}

func TestEventReportsAllStopsOnRepeatedToken(t *testing.T) {
	// A server that keeps handing back the same token must not loop forever.
	page := `{"event_reports":[{"id":1,"room_id":"!r:x","event_id":"$e","user_id":"@u:x","received_ts":1}],"next_token":3,"total":9}`
	c, _ := newTestClient(t, fakeResp{body: page}, fakeResp{body: page})
	n := 0
	for _, err := range c.EventReports.All(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 2 {
		t.Errorf("got %d reports", n)
	}
}

func TestEventReportsAllError(t *testing.T) {
	c, _ := newTestClient(t, fakeResp{status: 403, body: `{"errcode":"M_FORBIDDEN","error":"You are not a server admin"}`})
	var got error
	for _, err := range c.EventReports.All(context.Background(), nil) {
		got = err
	}
	if !IsForbidden(got) {
		t.Errorf("err = %v", got)
	}
}

func TestEventReportGetDelete(t *testing.T) {
	detail := `{"event_id":"$a","id":7,"reason":"spam","score":-100,"received_ts":1,
	 "canonical_alias":null,"room_id":"!r1:example.org","name":"Lobby","sender":"@bad:example.org",
	 "user_id":"@alice:example.org","event_json":{"type":"m.room.message","content":{"body":"buy now"}}}`
	c, ft := newTestClient(t, fakeResp{body: detail}, fakeResp{body: `{}`},
		fakeResp{status: 404, body: `{"errcode":"M_NOT_FOUND","error":"Event report not found"}`})
	ctx := context.Background()
	d, err := c.EventReports.Get(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if ft.reqs[0].method != http.MethodGet || ft.reqs[0].uri != "/_synapse/admin/v1/event_reports/7" {
		t.Errorf("get = %s %s", ft.reqs[0].method, ft.reqs[0].uri)
	}
	if d.ID != 7 || d.Reason != "spam" || d.Sender != "@bad:example.org" {
		t.Errorf("details = %+v", d.EventReport)
	}
	var ev struct {
		Type    string `json:"type"`
		Content struct {
			Body string `json:"body"`
		} `json:"content"`
	}
	if err := json.Unmarshal(d.Event, &ev); err != nil || ev.Type != "m.room.message" || ev.Content.Body != "buy now" {
		t.Errorf("event = %s %v", d.Event, err)
	}
	if err := c.EventReports.Delete(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if ft.reqs[1].method != http.MethodDelete || ft.reqs[1].uri != "/_synapse/admin/v1/event_reports/7" {
		t.Errorf("delete = %s %s", ft.reqs[1].method, ft.reqs[1].uri)
	}
	if err := c.EventReports.Delete(ctx, 8); !IsNotFound(err) {
		t.Errorf("missing report: %v", err)
	}
	n := len(ft.reqs)
	if _, err := c.EventReports.Get(ctx, -1); !errors.Is(err, errReportID) {
		t.Errorf("negative id, Get: %v", err)
	}
	if err := c.EventReports.Delete(ctx, -1); !errors.Is(err, errReportID) {
		t.Errorf("negative id, Delete: %v", err)
	}
	if len(ft.reqs) != n {
		t.Error("negative id was sent")
	}
}

func TestEventReportJSONRoundTrip(t *testing.T) {
	score := -40
	in := EventReportDetails{
		EventReport: EventReport{ID: 3, RoomID: "!r:x", EventID: "$e", UserID: "@u:x", Reason: "rude", Score: &score},
		Event:       json.RawMessage(`{"type":"m.room.message"}`),
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"reason":"rude"`, `"score":-40`, `"event_json":{"type":"m.room.message"}`, `"id":3`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s in %s", want, b)
		}
	}
	var out EventReportDetails
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Reason != "rude" || out.Score == nil || *out.Score != -40 || string(out.Event) != `{"type":"m.room.message"}` {
		t.Errorf("round trip = %+v %s", out.EventReport, out.Event)
	}
	// Empty event: no event_json key, no error.
	b, err = json.Marshal(EventReportDetails{EventReport: EventReport{ID: 2}, Event: json.RawMessage{}})
	if err != nil || strings.Contains(string(b), "event_json") {
		t.Errorf("empty event = %s %v", b, err)
	}
	// Key order matches a plain report.
	p, _ := json.Marshal(EventReport{ID: 2})
	if !strings.HasPrefix(string(b), strings.TrimSuffix(string(p), "}")) {
		t.Errorf("key order: %s vs %s", b, p)
	}
	// A plain report has no event_json key at all.
	b, _ = json.Marshal(EventReport{ID: 1})
	if strings.Contains(string(b), "event_json") || !strings.Contains(string(b), `"score":null`) {
		t.Errorf("plain report = %s", b)
	}
}

func TestUserReports(t *testing.T) {
	page := `{"user_reports":[{"id":2,"received_ts":1700000000000,"target_user_id":"@bad:example.org",
	 "user_id":"@alice:example.org","reason":"spam bot"}],"next_token":1,"total":2}`
	page2 := `{"user_reports":[{"id":1,"received_ts":1600000000000,"target_user_id":"@bad:example.org",
	 "user_id":"@bob:example.org","reason":""}],"total":2}`
	c, ft := newTestClient(t,
		fakeResp{body: page}, fakeResp{body: page2},
		fakeResp{body: `{"id":2,"received_ts":1700000000000,"target_user_id":"@bad:example.org","user_id":"@alice:example.org","reason":"spam bot"}`},
		fakeResp{body: `{}`},
	)
	ctx := context.Background()
	var got []UserReport
	for r, err := range c.UserReports.All(ctx, &ListUserReportsOptions{Limit: 1, Dir: "b", UserID: "alice", TargetUserID: "@bad"}) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if len(got) != 2 || got[0].TargetUserID != "@bad:example.org" || got[0].Reason != "spam bot" || got[1].UserID != "@bob:example.org" {
		t.Errorf("reports = %+v", got)
	}
	if u := ft.reqs[0].uri; u != "/_synapse/admin/v1/user_reports?dir=b&limit=1&target_user_id=%40bad&user_id=alice" {
		t.Errorf("first uri = %s", u)
	}
	if u := ft.reqs[1].uri; !strings.Contains(u, "from=1") {
		t.Errorf("second uri = %s", u)
	}
	r, err := c.UserReports.Get(ctx, 2)
	if err != nil || r.ID != 2 || r.ReceivedTS != 1700000000000 {
		t.Errorf("get = %+v %v", r, err)
	}
	if err := c.UserReports.Delete(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if ft.reqs[3].method != http.MethodDelete || ft.reqs[3].uri != "/_synapse/admin/v1/user_reports/2" {
		t.Errorf("delete = %s %s", ft.reqs[3].method, ft.reqs[3].uri)
	}
	if err := c.UserReports.Delete(ctx, -5); err == nil {
		t.Error("negative id accepted")
	}
}
