package synapseadmin

import (
	"context"
	"errors"
	"testing"
)

func TestUsersLoginAs(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"access_token":"tok1"}`},
		fakeResp{body: `{"access_token":"tok2"}`},
		fakeResp{status: 400, body: `{"errcode":"M_UNKNOWN","message":"Cannot use admin API to login as self"}`},
	)
	ctx := context.Background()
	tok, err := c.Users.LoginAs(ctx, "@a:example.org", 0)
	if err != nil || tok != "tok1" {
		t.Fatalf("got %q, %v", tok, err)
	}
	tok, err = c.Users.LoginAs(ctx, "@a:example.org", 1767225600000)
	if err != nil || tok != "tok2" {
		t.Fatalf("got %q, %v", tok, err)
	}
	if _, err := c.Users.LoginAs(ctx, "@me:example.org", 0); !errors.Is(err, &Error{StatusCode: 400}) {
		t.Errorf("self login err = %v", err)
	}
	if ft.reqs[0].method != "POST" || ft.reqs[0].uri != "/_synapse/admin/v1/users/@a:example.org/login" || string(ft.reqs[0].body) != `{}` {
		t.Errorf("req0 = %s %s %s", ft.reqs[0].method, ft.reqs[0].uri, ft.reqs[0].body)
	}
	if string(ft.reqs[1].body) != `{"valid_until_ms":1767225600000}` {
		t.Errorf("req1 body = %s", ft.reqs[1].body)
	}
}

func TestUsersActivityCounts(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"invite_count":30}`},
		fakeResp{body: `{"cumulative_joined_room_count":4}`},
		fakeResp{status: 404, body: `{"errcode":"M_UNRECOGNIZED","message":"Unrecognized request"}`},
	)
	ctx := context.Background()
	n, err := c.Users.SentInviteCount(ctx, "@a b:example.org", 1700000000000)
	if err != nil || n != 30 {
		t.Fatalf("invites = %d, %v", n, err)
	}
	n, err = c.Users.CumulativeJoinedRoomCount(ctx, "@a:example.org", 0)
	if err != nil || n != 4 {
		t.Fatalf("joined = %d, %v", n, err)
	}
	if _, err := c.Users.SentInviteCount(ctx, "@a:example.org", 0); !HasErrCode(err, ErrCodeUnrecognized) {
		t.Errorf("old server err = %v", err)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v1/users/@a%20b:example.org/sent_invite_count?from_ts=1700000000000" {
		t.Errorf("uri0 = %s", got)
	}
	if got := ft.reqs[1].uri; got != "/_synapse/admin/v1/users/@a:example.org/cumulative_joined_room_count?from_ts=0" {
		t.Errorf("uri1 = %s", got)
	}
}

func TestUsersListOnlyDeactivated(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"users":[{"name":"@gone:example.org","deactivated":true}],"total":1}`},
		fakeResp{body: `{"users":[],"total":0}`},
		fakeResp{body: `{"users":[{"name":"@g1:example.org","deactivated":true}],"next_token":"1","total":2}`},
		fakeResp{body: `{"users":[{"name":"@g2:example.org","deactivated":true}],"total":2}`},
	)
	ctx := context.Background()
	l, err := c.Users.List(ctx, &ListUsersOptions{OnlyDeactivated: true, Limit: 5})
	if err != nil || len(l.Users) != 1 || !l.Users[0].Deactivated {
		t.Fatalf("list = %+v, %v", l, err)
	}
	if _, err := c.Users.List(ctx, &ListUsersOptions{Deactivated: true}); err != nil {
		t.Fatal(err)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v3/users?deactivated=true&limit=5" {
		t.Errorf("uri0 = %s", got)
	}
	if got := ft.reqs[1].uri; got != "/_synapse/admin/v2/users?deactivated=true" {
		t.Errorf("uri1 = %s", got)
	}
	n := 0
	for _, err := range c.Users.All(ctx, &ListUsersOptions{OnlyDeactivated: true, Limit: 1}) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 2 || ft.reqs[2].uri != "/_synapse/admin/v3/users?deactivated=true&limit=1" ||
		ft.reqs[3].uri != "/_synapse/admin/v3/users?deactivated=true&from=1&limit=1" {
		t.Errorf("All paged %d users via %s, %s", n, ft.reqs[2].uri, ft.reqs[3].uri)
	}
}

func TestMediaQuarantineChanges(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"next_batch":2,"changes":[{"origin":"example.org","media_id":"m1","quarantined":true},{"origin":"remote.example.org","media_id":"m2","quarantined":1}]}`},
		fakeResp{body: `{"next_batch":3,"changes":[{"origin":"example.org","media_id":"m1","quarantined":0}]}`},
		fakeResp{body: `{"next_batch":3,"changes":[]}`},
	)
	var got []QuarantineChange
	for ch, err := range c.Media.AllQuarantineChanges(context.Background(), 0) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, ch)
	}
	if len(got) != 3 || got[1].Origin != "remote.example.org" || !got[0].Quarantined || !got[1].Quarantined || got[2].Quarantined {
		t.Fatalf("changes = %+v", got)
	}
	want := []string{
		"/_synapse/admin/v1/media/quarantine_changes",
		"/_synapse/admin/v1/media/quarantine_changes?from=2",
		"/_synapse/admin/v1/media/quarantine_changes?from=3",
	}
	for i, w := range want {
		if ft.reqs[i].uri != w {
			t.Errorf("uri%d = %s, want %s", i, ft.reqs[i].uri, w)
		}
	}
}

func TestMediaQuarantineChangesStopsOnError(t *testing.T) {
	c, _ := newTestClient(t,
		fakeResp{status: 400, body: `{"errcode":"M_INVALID_PARAM","message":"bad from"}`},
	)
	n := 0
	for _, err := range c.Media.AllQuarantineChanges(context.Background(), 99) {
		n++
		if !HasErrCode(err, ErrCodeInvalidParam) {
			t.Errorf("err = %v", err)
		}
	}
	if n != 1 {
		t.Errorf("yielded %d times", n)
	}
}
