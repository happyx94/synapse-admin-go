package synapseadmin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestRoomsMessages(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"chunk":[{"event_id":"$1"},{"event_id":"$2"}],"start":"s0","end":"t1"}`},
		fakeResp{body: `{"chunk":[],"start":"t1","end":"t2"}`},
		fakeResp{body: `{"chunk":[{"event_id":"$3"}],"start":"t2"}`},
	)
	ctx := context.Background()
	var ids []string
	opts := &RoomMessagesOptions{Dir: "b", Limit: 2, Filter: map[string]any{"types": []string{"m.room.message"}}}
	for ev, err := range c.Rooms.AllMessages(ctx, "!r:example.org", opts) {
		if err != nil {
			t.Fatal(err)
		}
		var e struct {
			EventID string `json:"event_id"`
		}
		json.Unmarshal(ev, &e)
		ids = append(ids, e.EventID)
	}
	if strings.Join(ids, ",") != "$1,$2,$3" {
		t.Errorf("ids = %v", ids)
	}
	if opts.From != "" {
		t.Error("AllMessages changed the caller's options")
	}
	r := ft.reqs[0]
	if !strings.HasPrefix(r.uri, "/_synapse/admin/v1/rooms/%21r:example.org/messages?") {
		t.Errorf("uri = %s", r.uri)
	}
	q, _ := url.ParseQuery(r.uri[strings.Index(r.uri, "?")+1:])
	if q.Get("dir") != "b" || q.Get("limit") != "2" || q.Get("filter") != `{"types":["m.room.message"]}` || q.Has("from") {
		t.Errorf("first query = %v", q)
	}
	// An empty chunk with an end token must not stop pagination.
	if q, _ := url.ParseQuery(ft.reqs[2].uri[strings.Index(ft.reqs[2].uri, "?")+1:]); q.Get("from") != "t2" {
		t.Errorf("third query = %v", q)
	}
}

func TestRoomsMessagesBadFilter(t *testing.T) {
	c, _ := newTestClient(t)
	if _, err := c.Rooms.Messages(context.Background(), "!r:example.org", &RoomMessagesOptions{Filter: func() {}}); err == nil {
		t.Error("unencodable filter accepted")
	}
}

func TestRoomsMessagesStopsOnRepeatedToken(t *testing.T) {
	c, _ := newTestClient(t,
		fakeResp{body: `{"chunk":[{"event_id":"$1"}],"end":"t1"}`},
		fakeResp{body: `{"chunk":[],"end":"t1"}`},
	)
	n := 0
	for _, err := range c.Rooms.AllMessages(context.Background(), "!r:example.org", nil) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 1 {
		t.Errorf("n = %d", n)
	}
}

func TestRoomsEventContext(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{"event":{"event_id":"$e"},"events_before":[{}],"events_after":[{},{}],"state":[],"start":"a","end":"b"}`})
	ec, err := c.Rooms.EventContext(context.Background(), "!r:example.org", "$e/1", &EventContextOptions{Limit: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(ec.EventsBefore) != 1 || len(ec.EventsAfter) != 2 || ec.Start != "a" || ec.End != "b" || !strings.Contains(string(ec.Event), "$e") {
		t.Errorf("context = %+v", ec)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v1/rooms/%21r:example.org/context/$e%2F1?limit=4" {
		t.Errorf("uri = %s", got)
	}
}

func TestRoomsTimestampToEvent(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"event_id":"$x","origin_server_ts":1700000000123}`},
		fakeResp{status: 404, body: `{"errcode":"M_NOT_FOUND","error":"no event"}`},
	)
	ctx := context.Background()
	e, err := c.Rooms.TimestampToEvent(ctx, "!r:example.org", 1700000000000, "b")
	if err != nil || e.EventID != "$x" || e.OriginServerTS != 1700000000123 {
		t.Fatalf("got %+v, %v", e, err)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v1/rooms/%21r:example.org/timestamp_to_event?dir=b&ts=1700000000000" {
		t.Errorf("uri = %s", got)
	}
	if _, err := c.Rooms.TimestampToEvent(ctx, "!r:example.org", 1, ""); !IsNotFound(err) {
		t.Errorf("not found = %v", err)
	}
	if got := ft.reqs[1].uri; strings.Contains(got, "dir=") {
		t.Errorf("empty dir sent: %s", got)
	}
}

func TestRoomsForwardExtremities(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"count":1,"results":[{"event_id":"$f","state_group":439,"depth":123,"received_ts":1611263016761}]}`},
		fakeResp{body: `{"deleted":3}`},
	)
	ctx := context.Background()
	fx, err := c.Rooms.ForwardExtremities(ctx, "#a:example.org")
	if err != nil || len(fx) != 1 || fx[0] != (ForwardExtremity{"$f", 439, 123, 1611263016761}) {
		t.Fatalf("got %+v, %v", fx, err)
	}
	n, err := c.Rooms.DeleteForwardExtremities(ctx, "#a:example.org")
	if err != nil || n != 3 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	if r := ft.reqs[1]; r.method != http.MethodDelete || r.uri != "/_synapse/admin/v1/rooms/%23a:example.org/forward_extremities" {
		t.Errorf("req = %s %s", r.method, r.uri)
	}
}

func TestRoomsHierarchy(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"rooms":[{"room_id":"!s:example.org","room_type":"m.space","children_state":[{"type":"m.space.child"}],"num_joined_members":2,"world_readable":true}],"next_batch":"n1"}`},
		fakeResp{body: `{"rooms":[{"room_id":"!c:example.org","name":"Child"}]}`},
	)
	depth := 0
	var got []HierarchyRoom
	for r, err := range c.Rooms.AllHierarchy(context.Background(), "!s:example.org", &HierarchyOptions{Limit: 1, MaxDepth: &depth}) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if len(got) != 2 || got[0].RoomType != "m.space" || len(got[0].ChildrenState) != 1 || got[0].NumJoinedMembers != 2 ||
		!got[0].WorldReadable || got[1].Name != "Child" {
		t.Errorf("rooms = %+v", got)
	}
	if u := ft.reqs[0].uri; u != "/_synapse/admin/v1/rooms/%21s:example.org/hierarchy?limit=1&max_depth=0" {
		t.Errorf("first uri = %s", u)
	}
	if u := ft.reqs[1].uri; u != "/_synapse/admin/v1/rooms/%21s:example.org/hierarchy?from=n1&limit=1&max_depth=0" {
		t.Errorf("second uri = %s", u)
	}
}
