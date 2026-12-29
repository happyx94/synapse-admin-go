package synapseadmin

import (
	"context"
	"encoding/json"
	"testing"
)

func TestUsersPushers(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{"pushers":[{"app_display_name":"Push","app_id":"m.http","data":{"url":"https://push.example.org/_matrix/push/v1/notify","format":"event_id_only","brand":"x"},
		"device_display_name":"phone","kind":"http","lang":"en","profile_tag":"","pushkey":"abc","enabled":true,"device_id":"DEV"}],"total":1}`})
	ps, err := c.Users.Pushers(context.Background(), "@a:example.org")
	if err != nil || len(ps) != 1 {
		t.Fatalf("got %+v, %v", ps, err)
	}
	p := ps[0]
	if p.AppID != "m.http" || p.Kind != "http" || p.Pushkey != "abc" || !p.Enabled || p.DeviceID != "DEV" ||
		p.Data.URL != "https://push.example.org/_matrix/push/v1/notify" || p.Data.Format != "event_id_only" || p.Data.Extra["brand"] != "x" {
		t.Errorf("pusher = %+v", p)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v1/users/@a:example.org/pushers" {
		t.Errorf("uri = %s", got)
	}
	b, err := json.Marshal(p.Data)
	if err != nil || string(b) != `{"brand":"x","format":"event_id_only","url":"https://push.example.org/_matrix/push/v1/notify"}` {
		t.Errorf("marshal = %s, %v", b, err)
	}
}

func TestPusherDataNull(t *testing.T) {
	var p Pusher
	if err := json.Unmarshal([]byte(`{"kind":"email","data":null}`), &p); err != nil || p.Data.URL != "" {
		t.Errorf("null data: %+v %v", p, err)
	}
}

func TestUsersAccountDataAndMemberships(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"account_data":{"global":{"m.direct":{"@b:example.org":["!d:example.org"]}},"rooms":{"!r:example.org":{"m.fully_read":{"event_id":"$e"}}}}}`},
		fakeResp{body: `{"memberships":{"!r:example.org":"join","!l:example.org":"leave"}}`},
	)
	ctx := context.Background()
	ad, err := c.Users.AccountData(ctx, "@a:example.org")
	if err != nil || string(ad.Global["m.direct"]) != `{"@b:example.org":["!d:example.org"]}` ||
		string(ad.Rooms["!r:example.org"]["m.fully_read"]) != `{"event_id":"$e"}` {
		t.Fatalf("account data = %+v, %v", ad, err)
	}
	m, err := c.Users.Memberships(ctx, "@a:example.org")
	if err != nil || len(m) != 2 || m["!l:example.org"] != "leave" {
		t.Fatalf("memberships = %v, %v", m, err)
	}
	if ft.reqs[0].uri != "/_synapse/admin/v1/users/@a:example.org/accountdata" || ft.reqs[1].uri != "/_synapse/admin/v1/users/@a:example.org/memberships" {
		t.Errorf("uris = %s %s", ft.reqs[0].uri, ft.reqs[1].uri)
	}
}

func TestUsersDevicesWrite(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{status: 201, body: `{}`},
		fakeResp{body: `{"device_id":"BOT/1","display_name":"bridge","user_id":"@a:example.org"}`},
		fakeResp{body: `{}`},
		fakeResp{body: `{}`},
		fakeResp{body: `{}`},
	)
	ctx := context.Background()
	if err := c.Users.CreateDevice(ctx, "@a:example.org", "BOT/1"); err != nil {
		t.Fatal(err)
	}
	d, err := c.Users.Device(ctx, "@a:example.org", "BOT/1")
	if err != nil || d.DeviceID != "BOT/1" || d.DisplayName != "bridge" {
		t.Fatalf("device = %+v, %v", d, err)
	}
	if err := c.Users.SetDeviceDisplayName(ctx, "@a:example.org", "BOT/1", "renamed"); err != nil {
		t.Fatal(err)
	}
	if err := c.Users.DeleteDevices(ctx, "@a:example.org", []string{"A", "B"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Users.DeleteDevices(ctx, "@a:example.org", nil); err != nil {
		t.Fatal(err)
	}
	want := []struct{ method, uri, body string }{
		{"POST", "/_synapse/admin/v2/users/@a:example.org/devices", `{"device_id":"BOT/1"}`},
		{"GET", "/_synapse/admin/v2/users/@a:example.org/devices/BOT%2F1", ``},
		{"PUT", "/_synapse/admin/v2/users/@a:example.org/devices/BOT%2F1", `{"display_name":"renamed"}`},
		{"POST", "/_synapse/admin/v2/users/@a:example.org/delete_devices", `{"devices":["A","B"]}`},
		{"POST", "/_synapse/admin/v2/users/@a:example.org/delete_devices", `{"devices":[]}`},
	}
	for i, w := range want {
		r := ft.reqs[i]
		if r.method != w.method || r.uri != w.uri || string(r.body) != w.body {
			t.Errorf("req %d = %s %s %s, want %s %s %s", i, r.method, r.uri, r.body, w.method, w.uri, w.body)
		}
	}
}

func TestPusherDataClearedFieldStaysOut(t *testing.T) {
	var d PusherData
	if err := json.Unmarshal([]byte(`{"url":"https://push.example.com/_matrix/push/v1/notify","x":1}`), &d); err != nil {
		t.Fatal(err)
	}
	d.URL = ""
	b, err := json.Marshal(d)
	if err != nil || string(b) != `{"x":1}` {
		t.Errorf("marshal = %s, %v", b, err)
	}
}
