package synapseadmin

import (
	"context"
	"slices"
	"testing"
)

func TestRoomVersions(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"capabilities":{"m.change_password":{"enabled":true},"m.room_versions":{"default":"10","available":{"1":"stable","10":"stable","2":"stable","11":"stable","12":"stable","org.matrix.msc2176":"unstable","9":"stable"}}}}`},
		fakeResp{body: `{"capabilities":{}}`},
	)
	ctx := context.Background()
	rv, err := c.Server.RoomVersions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r := ft.reqs[0]; r.method != "GET" || r.uri != "/_matrix/client/v3/capabilities" {
		t.Errorf("request = %s %s", r.method, r.uri)
	}
	if rv.Default != "10" || !rv.IsAvailable("12") || rv.IsAvailable("13") {
		t.Errorf("versions = %+v", rv)
	}
	if !rv.IsStable("11") || rv.IsStable("org.matrix.msc2176") || rv.IsStable("13") {
		t.Errorf("stability wrong: %+v", rv)
	}
	rv.Available["010"] = "stable"
	want := []string{"1", "2", "9", "10", "11", "12", "010", "org.matrix.msc2176"}
	if got := rv.Sorted(); !slices.Equal(got, want) {
		t.Errorf("sorted = %v, want %v", got, want)
	}
	if _, err := c.Server.RoomVersions(ctx); err == nil {
		t.Error("missing m.room_versions: no error")
	}
}

func TestWhoAmI(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"user_id":"@admin:example.org","device_id":"D"}`},
		fakeResp{body: `{}`},
	)
	ctx := context.Background()
	id, err := c.WhoAmI(ctx)
	if err != nil || id != "@admin:example.org" {
		t.Fatalf("whoami = %q %v", id, err)
	}
	if got := ft.reqs[0].uri; got != "/_matrix/client/v3/account/whoami" {
		t.Errorf("uri = %s", got)
	}
	if _, err := c.WhoAmI(ctx); err == nil {
		t.Error("empty user_id: no error")
	}
}

func TestRoomsUpgrade(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"replacement_room":"!new:example.org"}`},
		fakeResp{body: `{"replacement_room":"!newer:example.org"}`},
		fakeResp{status: 400, body: `{"errcode":"M_UNSUPPORTED_ROOM_VERSION","error":"Your homeserver does not support this room version"}`},
		fakeResp{status: 403, body: `{"errcode":"M_FORBIDDEN","error":"You don't have permission to upgrade the room"}`},
		fakeResp{body: `{}`},
	)
	ctx := context.Background()
	id, err := c.Rooms.Upgrade(ctx, "!old:example.org", UpgradeRoomRequest{NewVersion: "11"})
	if err != nil || id != "!new:example.org" {
		t.Fatalf("upgrade = %q %v", id, err)
	}
	if r := ft.reqs[0]; r.method != "POST" || r.uri != "/_matrix/client/v3/rooms/%21old:example.org/upgrade" {
		t.Errorf("request = %s %s", r.method, r.uri)
	}
	if m := bodyMap(t, ft.reqs[0].body); m["new_version"] != "11" || len(m) != 1 {
		t.Errorf("body = %v", m)
	}
	if _, err := c.Rooms.Upgrade(ctx, "!old:example.org", UpgradeRoomRequest{NewVersion: "12", AdditionalCreators: []string{"@bob:example.org"}}); err != nil {
		t.Fatal(err)
	}
	m := bodyMap(t, ft.reqs[1].body)
	if cr, _ := m["additional_creators"].([]any); len(cr) != 1 || cr[0] != "@bob:example.org" {
		t.Errorf("creators body = %v", m)
	}
	if _, err := c.Rooms.Upgrade(ctx, "!old:example.org", UpgradeRoomRequest{NewVersion: "99"}); !HasErrCode(err, ErrCodeUnsupportedRoomVersion) {
		t.Errorf("unsupported err = %v", err)
	}
	if _, err := c.Rooms.Upgrade(ctx, "!old:example.org", UpgradeRoomRequest{NewVersion: "11"}); !IsForbidden(err) {
		t.Errorf("forbidden err = %v", err)
	}
	if _, err := c.Rooms.Upgrade(ctx, "!old:example.org", UpgradeRoomRequest{NewVersion: "11"}); err == nil {
		t.Error("missing replacement_room: no error")
	}
	if _, err := c.Rooms.Upgrade(ctx, "!old:example.org", UpgradeRoomRequest{}); err == nil {
		t.Error("empty version: no error")
	}
}

func TestRoomsJoinSelf(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{"room_id":"!r:example.org"}`})
	id, err := c.Rooms.JoinSelf(context.Background(), "#room:example.org", "a.example", "b.example")
	if err != nil || id != "!r:example.org" {
		t.Fatalf("join = %q %v", id, err)
	}
	if r := ft.reqs[0]; r.method != "POST" || r.uri != "/_matrix/client/v3/join/%23room:example.org?via=a.example&via=b.example" || string(r.body) != "{}" {
		t.Errorf("request = %s %s %s", r.method, r.uri, r.body)
	}
}
