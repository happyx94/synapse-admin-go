package synapseadmin

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

const destinationsPage1 = `{"destinations":[
 {"destination":"a.example","retry_last_ts":0,"retry_interval":0,"failure_ts":null,"last_successful_stream_ordering":12},
 {"destination":"b.example","retry_last_ts":1700000000000,"retry_interval":600000,"failure_ts":1699999000000,"last_successful_stream_ordering":null}
],"total":3,"next_token":"2"}`

const destinationsPage2 = `{"destinations":[
 {"destination":"c.example","retry_last_ts":0,"retry_interval":0,"failure_ts":null,"last_successful_stream_ordering":null}
],"total":3}`

func TestListDestinations(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: destinationsPage1})
	l, err := c.Federation.ListDestinations(context.Background(), &ListDestinationsOptions{
		From: "4", Limit: 2, OrderBy: DestinationOrderFailureTS, Dir: "b", Destination: "ex_mple",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "/_synapse/admin/v1/federation/destinations?destination=ex_mple&dir=b&from=4&limit=2&order_by=failure_ts"
	if got := ft.reqs[0].uri; got != want {
		t.Errorf("uri = %s", got)
	}
	if l.Total != 3 || l.NextToken != "2" || len(l.Destinations) != 2 {
		t.Fatalf("page = %+v", l)
	}
	a, b := l.Destinations[0], l.Destinations[1]
	if a.Destination != "a.example" || a.Failing() || a.FailureTS != nil ||
		a.LastSuccessfulStreamOrdering == nil || *a.LastSuccessfulStreamOrdering != 12 {
		t.Errorf("a = %+v", a)
	}
	if !b.Failing() || b.RetryInterval != 600000 || b.FailureTS == nil || *b.FailureTS != 1699999000000 ||
		b.LastSuccessfulStreamOrdering != nil {
		t.Errorf("b = %+v", b)
	}
}

func TestListDestinationsNilOptions(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{"destinations":[],"total":0}`})
	l, err := c.Federation.ListDestinations(context.Background(), nil)
	if err != nil || l.Total != 0 || len(l.Destinations) != 0 || l.NextToken != "" {
		t.Fatalf("%+v %v", l, err)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v1/federation/destinations" {
		t.Errorf("uri = %s", got)
	}
}

func TestAllDestinations(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: destinationsPage1}, fakeResp{body: destinationsPage2})
	var names []string
	for d, err := range c.Federation.AllDestinations(context.Background(), &ListDestinationsOptions{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, d.Destination)
	}
	if len(names) != 3 || names[2] != "c.example" {
		t.Errorf("names = %v", names)
	}
	if got := ft.reqs[1].uri; got != "/_synapse/admin/v1/federation/destinations?from=2&limit=2" {
		t.Errorf("second page uri = %s", got)
	}
}

func TestAllDestinationsStopsEarly(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: destinationsPage1})
	for range c.Federation.AllDestinations(context.Background(), nil) {
		break
	}
	if len(ft.reqs) != 1 {
		t.Errorf("requests = %d", len(ft.reqs))
	}
}

func TestAllDestinationsError(t *testing.T) {
	c, _ := newTestClient(t, fakeResp{status: 403, body: `{"errcode":"M_FORBIDDEN","error":"You are not a server admin"}`})
	var got error
	for _, err := range c.Federation.AllDestinations(context.Background(), nil) {
		got = err
	}
	if !IsForbidden(got) {
		t.Errorf("err = %v", got)
	}
}

func TestDestination(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"destination":"b.example:8448","retry_last_ts":5,"retry_interval":10,"failure_ts":4,"last_successful_stream_ordering":null}`},
		fakeResp{status: 404, body: `{"errcode":"M_NOT_FOUND","error":"Unknown destination"}`})
	ctx := context.Background()
	d, err := c.Federation.GetDestination(ctx, "b.example:8448")
	if err != nil {
		t.Fatal(err)
	}
	if r := ft.reqs[0]; r.method != http.MethodGet || r.uri != "/_synapse/admin/v1/federation/destinations/b.example:8448" {
		t.Errorf("request = %s %s", r.method, r.uri)
	}
	if d.Destination != "b.example:8448" || !d.Failing() || d.RetryInterval != 10 || d.FailureTS == nil || *d.FailureTS != 4 {
		t.Errorf("d = %+v", d)
	}
	if _, err := c.Federation.GetDestination(ctx, "gone.example"); !IsNotFound(err) {
		t.Errorf("unknown: %v", err)
	}
	if _, err := c.Federation.GetDestination(ctx, ""); !errors.Is(err, ErrEmptyDestination) || len(ft.reqs) != 2 {
		t.Errorf("empty destination: %v, %d requests", err, len(ft.reqs))
	}
}

func TestDestinationEscapesName(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{}`}, fakeResp{body: `{"rooms":[],"total":0}`}, fakeResp{body: `{}`})
	ctx := context.Background()
	if _, err := c.Federation.GetDestination(ctx, "a/b?c"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Federation.ListDestinationRooms(ctx, "a/b?c", nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Federation.ResetConnection(ctx, "a/b?c"); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{
		"/_synapse/admin/v1/federation/destinations/a%2Fb%3Fc",
		"/_synapse/admin/v1/federation/destinations/a%2Fb%3Fc/rooms",
		"/_synapse/admin/v1/federation/destinations/a%2Fb%3Fc/reset_connection",
	} {
		if got := ft.reqs[i].uri; got != want {
			t.Errorf("uri %d = %s", i, got)
		}
	}
}

func TestDestinationRooms(t *testing.T) {
	page1 := `{"rooms":[{"room_id":"!a:x","stream_ordering":8},{"room_id":"!b:x","stream_ordering":9}],"total":3,"next_token":"2"}`
	page2 := `{"rooms":[{"room_id":"!c:x","stream_ordering":10}],"total":3}`
	c, ft := newTestClient(t, fakeResp{body: page1}, fakeResp{body: page1}, fakeResp{body: page2})
	ctx := context.Background()
	l, err := c.Federation.ListDestinationRooms(ctx, "x", &ListDestinationRoomsOptions{From: "1", Limit: 2, Dir: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v1/federation/destinations/x/rooms?dir=b&from=1&limit=2" {
		t.Errorf("uri = %s", got)
	}
	if l.Total != 3 || l.NextToken != "2" || len(l.Rooms) != 2 || l.Rooms[1].RoomID != "!b:x" || l.Rooms[1].StreamOrdering != 9 {
		t.Errorf("page = %+v", l)
	}
	var ids []string
	for r, err := range c.Federation.AllDestinationRooms(ctx, "x", &ListDestinationRoomsOptions{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.RoomID)
	}
	if len(ids) != 3 || ids[2] != "!c:x" {
		t.Errorf("ids = %v", ids)
	}
	if got := ft.reqs[2].uri; got != "/_synapse/admin/v1/federation/destinations/x/rooms?from=2&limit=2" {
		t.Errorf("second page uri = %s", got)
	}
	if _, err := c.Federation.ListDestinationRooms(ctx, "", nil); err == nil {
		t.Error("empty destination accepted")
	}
	for _, err := range c.Federation.AllDestinationRooms(ctx, "", nil) {
		if err == nil {
			t.Error("empty destination accepted by All")
		}
	}
	if len(ft.reqs) != 3 {
		t.Errorf("requests = %d", len(ft.reqs))
	}
}

func TestAllDestinationRoomsStopsOnRepeatedToken(t *testing.T) {
	// A server that keeps handing back the same token must not loop forever.
	page := `{"rooms":[{"room_id":"!a:x","stream_ordering":1}],"total":9,"next_token":3}`
	c, _ := newTestClient(t, fakeResp{body: page}, fakeResp{body: page})
	n := 0
	for _, err := range c.Federation.AllDestinationRooms(context.Background(), "x", nil) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 2 {
		t.Errorf("got %d rooms", n)
	}
}

func TestResetConnection(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{}`},
		fakeResp{status: 400, body: `{"errcode":"M_UNKNOWN","error":"The retry timing does not need to be reset for this destination."}`})
	ctx := context.Background()
	if err := c.Federation.ResetConnection(ctx, "b.example"); err != nil {
		t.Fatal(err)
	}
	r := ft.reqs[0]
	if r.method != http.MethodPost || r.uri != "/_synapse/admin/v1/federation/destinations/b.example/reset_connection" || string(r.body) != "{}" {
		t.Errorf("request = %s %s %s", r.method, r.uri, r.body)
	}
	if err := c.Federation.ResetConnection(ctx, "a.example"); !HasErrCode(err, ErrCodeUnknown) {
		t.Errorf("not failing: %v", err)
	}
	if err := c.Federation.ResetConnection(ctx, ""); err == nil || len(ft.reqs) != 2 {
		t.Errorf("empty destination: %v", err)
	}
}
