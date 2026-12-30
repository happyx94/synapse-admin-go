//go:build integration

package synapseadmin

// Integration tests run against a real Synapse. CI starts one in Docker; see
// .github/workflows/ci.yml. Locally:
//
//	SYNAPSE_URL=http://127.0.0.1:8008 SYNAPSE_ADMIN_TOKEN=... go test -tags integration ./...

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func integrationClient(t *testing.T) (*Client, string, string) {
	t.Helper()
	base, tok := os.Getenv("SYNAPSE_URL"), os.Getenv("SYNAPSE_ADMIN_TOKEN")
	if base == "" || tok == "" {
		t.Skip("SYNAPSE_URL and SYNAPSE_ADMIN_TOKEN not set")
	}
	c, err := New(base, tok)
	if err != nil {
		t.Fatal(err)
	}
	return c, base, tok
}

// clientAPI calls the Matrix client-server API, for setup the admin API can't do.
func clientAPI(t *testing.T, base, tok, method, path, contentType string, body []byte, out any) {
	t.Helper()
	req, err := http.NewRequest(method, strings.TrimRight(base, "/")+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var b bytes.Buffer
		b.ReadFrom(resp.Body)
		t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, b.String())
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func TestIntegration(t *testing.T) {
	c, base, tok := integrationClient(t)
	ctx := context.Background()

	v, err := c.Server.Version(ctx)
	if err != nil || v == "" {
		t.Fatalf("version = %q, %v", v, err)
	}
	t.Logf("synapse %s", v)

	// Find our own user ID through whoami.
	var who struct {
		UserID string `json:"user_id"`
	}
	clientAPI(t, base, tok, "GET", "/_matrix/client/v3/account/whoami", "application/json", nil, &who)
	server := who.UserID[strings.Index(who.UserID, ":")+1:]
	if ok, err := c.Users.IsAdmin(ctx, who.UserID); !ok || err != nil {
		t.Fatalf("IsAdmin(self) = %v, %v", ok, err)
	}
	// The tests send a burst of messages; lift the message rate limit.
	if _, err := c.Users.SetRatelimitOverride(ctx, who.UserID, RatelimitOverride{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.Users.DeleteRatelimitOverride(context.Background(), who.UserID)
	})

	t.Run("users", func(t *testing.T) {
		uid := fmt.Sprintf("@it%d:%s", time.Now().UnixNano(), server)
		local := strings.TrimPrefix(uid[:strings.Index(uid, ":")], "@")
		if ok, err := c.Users.UsernameAvailable(ctx, local); !ok || err != nil {
			t.Fatalf("available before create = %v, %v", ok, err)
		}
		pw, name := "it-"+local, "Test User"
		u, created, err := c.Users.Put(ctx, uid, UserUpdate{Password: &pw, DisplayName: &name, UserType: Value("bot")})
		if err != nil || !created || u.Name != uid {
			t.Fatalf("create: %+v %v %v", u, created, err)
		}
		if ok, err := c.Users.UsernameAvailable(ctx, local); ok || err != nil {
			t.Fatalf("available after create = %v, %v", ok, err)
		}
		_, created, err = c.Users.Put(ctx, uid, UserUpdate{UserType: Null[string]()})
		if err != nil || created {
			t.Fatalf("modify: %v %v", created, err)
		}
		got, err := c.Users.Get(ctx, uid)
		if err != nil || got.DisplayName != name || got.UserType != "" {
			t.Fatalf("get: %+v %v", got, err)
		}
		found := false
		for u, err := range c.Users.All(ctx, &ListUsersOptions{Limit: 1}) {
			if err != nil {
				t.Fatal(err)
			}
			if u.Name == uid {
				found = true
			}
		}
		if !found {
			t.Errorf("%s not listed", uid)
		}
		if err := c.Users.SetAdmin(ctx, uid, true); err != nil {
			t.Fatal(err)
		}
		if ok, _ := c.Users.IsAdmin(ctx, uid); !ok {
			t.Error("SetAdmin(true) did not stick")
		}
		if err := c.Users.SetAdmin(ctx, uid, false); err != nil {
			t.Fatal(err)
		}
		if err := c.Users.SetShadowBan(ctx, uid, true); err != nil {
			t.Fatal(err)
		}
		if err := c.Users.SetShadowBan(ctx, uid, false); err != nil {
			t.Fatal(err)
		}
		if err := c.Users.ResetPassword(ctx, uid, pw+"2", true); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Users.Devices(ctx, uid); err != nil {
			t.Fatal(err)
		}
		if err := c.Users.Deactivate(ctx, uid, false); err != nil {
			t.Fatal(err)
		}
		got, err = c.Users.Get(ctx, uid)
		if err != nil || !got.Deactivated {
			t.Fatalf("after deactivate: %+v %v", got, err)
		}
		var gone, adminListed bool
		for u, err := range c.Users.All(ctx, &ListUsersOptions{OnlyDeactivated: true}) {
			if err != nil {
				t.Fatal(err)
			}
			gone = gone || u.Name == uid
			adminListed = adminListed || u.Name == who.UserID
			if !u.Deactivated {
				t.Errorf("OnlyDeactivated listed active user %s", u.Name)
			}
		}
		if !gone || adminListed {
			t.Errorf("OnlyDeactivated: deactivated user listed %v, admin listed %v", gone, adminListed)
		}
		if _, err := c.Users.Get(ctx, "@nobody-here:"+server); !IsNotFound(err) {
			t.Errorf("missing user err = %v", err)
		}
	})

	t.Run("login as and activity counts", func(t *testing.T) {
		start := time.Now().Add(-time.Minute).UnixMilli()
		u := fmt.Sprintf("@act%d:%s", time.Now().UnixNano(), server)
		if _, _, err := c.Users.Put(ctx, u, UserUpdate{}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Users.Deactivate(context.Background(), u, true) })
		utok, err := c.Users.LoginAs(ctx, u, time.Now().Add(time.Hour).UnixMilli())
		if err != nil || utok == "" {
			t.Fatalf("login as: %v", err)
		}
		var me struct {
			UserID string `json:"user_id"`
		}
		clientAPI(t, base, utok, "GET", "/_matrix/client/v3/account/whoami", "application/json", nil, &me)
		if me.UserID != u {
			t.Fatalf("whoami with login-as token = %q", me.UserID)
		}
		if devs, err := c.Users.Devices(ctx, u); err != nil || len(devs) != 0 {
			t.Errorf("login as created a device: %+v %v", devs, err)
		}
		if _, err := c.Users.LoginAs(ctx, who.UserID, 0); !errors.Is(err, &Error{StatusCode: 400}) {
			t.Errorf("login as self err = %v", err)
		}
		var cr struct {
			RoomID string `json:"room_id"`
		}
		clientAPI(t, base, utok, "POST", "/_matrix/client/v3/createRoom", "application/json",
			[]byte(`{"preset":"private_chat"}`), &cr)
		t.Cleanup(func() {
			bg := context.Background()
			id, err := c.Rooms.Delete(bg, cr.RoomID, DeleteRoomRequest{})
			if err == nil {
				eventually(t, "room delete", func() bool {
					st, _ := c.Rooms.DeleteStatus(bg, id)
					return st != nil && st.Done()
				})
			}
		})
		clientAPI(t, base, utok, "POST", "/_matrix/client/v3/rooms/"+url.PathEscape(cr.RoomID)+"/invite", "application/json",
			[]byte(`{"user_id":"`+who.UserID+`"}`), nil)
		eventually(t, "invite count", func() bool {
			n, err := c.Users.SentInviteCount(ctx, u, start)
			if err != nil {
				t.Fatal(err)
			}
			return n >= 1
		})
		if n, err := c.Users.SentInviteCount(ctx, u, time.Now().Add(time.Hour).UnixMilli()); err != nil || n != 0 {
			t.Errorf("future invite count = %d %v", n, err)
		}
		eventually(t, "joined count", func() bool {
			n, err := c.Users.CumulativeJoinedRoomCount(ctx, u, start)
			if err != nil {
				t.Fatal(err)
			}
			return n >= 1
		})
		clientAPI(t, base, utok, "POST", "/_matrix/client/v3/logout", "application/json", []byte(`{}`), nil)
	})

	t.Run("registration tokens", func(t *testing.T) {
		three := 3
		rt, err := c.RegistrationTokens.Create(ctx, NewRegistrationToken{UsesAllowed: &three, Length: 20})
		if err != nil || len(rt.Token) != 20 || rt.UsesAllowed == nil || *rt.UsesAllowed != 3 {
			t.Fatalf("create: %+v %v", rt, err)
		}
		rt2, err := c.RegistrationTokens.Update(ctx, rt.Token, RegistrationTokenUpdate{UsesAllowed: Null[int](), ExpiryTime: Value(time.Now().Add(time.Hour).UnixMilli())})
		if err != nil || rt2.UsesAllowed != nil || rt2.ExpiryTime == nil {
			t.Fatalf("update: %+v %v", rt2, err)
		}
		valid := true
		list, err := c.RegistrationTokens.List(ctx, &valid)
		if err != nil || !slices.ContainsFunc(list, func(x RegistrationToken) bool { return x.Token == rt.Token }) {
			t.Fatalf("list: %v %v", list, err)
		}
		if err := c.RegistrationTokens.Delete(ctx, rt.Token); err != nil {
			t.Fatal(err)
		}
		if _, err := c.RegistrationTokens.Get(ctx, rt.Token); !IsNotFound(err) {
			t.Errorf("get after delete err = %v", err)
		}
	})

	t.Run("background updates", func(t *testing.T) {
		st, err := c.BackgroundUpdates.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if on, err := c.BackgroundUpdates.Enabled(ctx); err != nil || on != st.Enabled {
			t.Fatalf("enabled = %v %v, status says %v", on, err, st.Enabled)
		}
		// A cutoff in 1970 matches no events. On a reused server the job may
		// still be queued from an earlier run, which Synapse answers with 400.
		err = c.BackgroundUpdates.StartEventResign(ctx, EventResignOptions{BeforeTS: 1})
		var e *Error
		if err != nil && !(errors.As(err, &e) && e.StatusCode == 400 && strings.Contains(e.Message, "already in queue")) {
			t.Fatalf("event_resign: %v", err)
		}
	})

	t.Run("room upgrade", func(t *testing.T) {
		rv, err := c.Server.RoomVersions(ctx)
		if err != nil || rv.Default == "" || !rv.IsStable("11") || !rv.IsAvailable("12") {
			t.Fatalf("room versions: %+v %v", rv, err)
		}
		if me, err := c.WhoAmI(ctx); err != nil || me != who.UserID {
			t.Fatalf("whoami = %q %v", me, err)
		}

		// A private v10 room owned by another local user, which the admin isn't in.
		owner := fmt.Sprintf("@up%d:%s", time.Now().UnixNano(), server)
		if _, _, err := c.Users.Put(ctx, owner, UserUpdate{}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Users.Deactivate(context.Background(), owner, true) })
		var login struct {
			AccessToken string `json:"access_token"`
		}
		if err := c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/users/"+seg(owner)+"/login", nil, map[string]any{}, &login); err != nil {
			t.Fatal(err)
		}
		var cr struct {
			RoomID string `json:"room_id"`
		}
		clientAPI(t, base, login.AccessToken, "POST", "/_matrix/client/v3/createRoom", "application/json",
			[]byte(`{"name":"Upgrade me","preset":"private_chat","room_version":"10"}`), &cr)
		rooms := []string{cr.RoomID}
		t.Cleanup(func() {
			for _, r := range rooms {
				c.Rooms.Delete(context.Background(), r, DeleteRoomRequest{})
			}
		})

		if _, err := c.Rooms.Upgrade(ctx, cr.RoomID, UpgradeRoomRequest{NewVersion: "11"}); !IsForbidden(err) {
			t.Fatalf("upgrade while not in the room: %v", err)
		}
		if err := c.Rooms.MakeRoomAdmin(ctx, cr.RoomID, ""); err != nil {
			t.Fatal(err)
		}
		// JoinUser (the admin join API) refuses private rooms the admin isn't
		// in, which is why JoinSelf exists. This checks Synapse, not us.
		if _, err := c.Rooms.JoinUser(ctx, cr.RoomID, who.UserID); !IsForbidden(err) {
			t.Logf("note: admin join to a private room no longer refused: %v", err)
		}
		if id, err := c.Rooms.JoinSelf(ctx, cr.RoomID); err != nil || id != cr.RoomID {
			t.Fatalf("join after make_room_admin: %q %v", id, err)
		}
		if _, err := c.Rooms.Upgrade(ctx, cr.RoomID, UpgradeRoomRequest{NewVersion: "no-such-version"}); !HasErrCode(err, ErrCodeUnsupportedRoomVersion) {
			t.Fatalf("unsupported version: %v", err)
		}
		newID, err := c.Rooms.Upgrade(ctx, cr.RoomID, UpgradeRoomRequest{NewVersion: "11"})
		if err != nil || newID == "" || newID == cr.RoomID {
			t.Fatalf("upgrade: %q %v", newID, err)
		}
		rooms = append(rooms, newID)
		eventually(t, "tombstone on the old room", func() bool {
			d, err := c.Rooms.Get(ctx, cr.RoomID)
			return err == nil && d.Tombstoned && d.ReplacementRoom == newID
		})
		eventually(t, "replacement room in the admin API", func() bool {
			d, err := c.Rooms.Get(ctx, newID)
			return err == nil && d.Version == "11" && d.Name == "Upgrade me"
		})

		// v12 takes extra creators.
		v12, err := c.Rooms.Upgrade(ctx, newID, UpgradeRoomRequest{NewVersion: "12", AdditionalCreators: []string{owner}})
		if err != nil {
			t.Fatalf("upgrade to 12: %v", err)
		}
		rooms = append(rooms, v12)
		type createEvent struct {
			Type    string `json:"type"`
			Content struct {
				RoomVersion        string   `json:"room_version"`
				AdditionalCreators []string `json:"additional_creators"`
			} `json:"content"`
		}
		var create createEvent
		eventually(t, "v12 create event", func() bool {
			st, err := c.Rooms.State(ctx, v12)
			if err != nil {
				return false
			}
			for _, ev := range st {
				var e createEvent
				if json.Unmarshal(ev, &e) == nil && e.Type == "m.room.create" {
					create = e
					return true
				}
			}
			return false
		})
		if create.Content.RoomVersion != "12" || !slices.Contains(create.Content.AdditionalCreators, owner) {
			t.Errorf("v12 create content: %+v", create.Content)
		}
	})

	t.Run("rooms and media", func(t *testing.T) {
		alias := fmt.Sprintf("it%d", time.Now().UnixNano())
		var cr struct {
			RoomID string `json:"room_id"`
		}
		clientAPI(t, base, tok, "POST", "/_matrix/client/v3/createRoom", "application/json",
			[]byte(`{"name":"Integration","room_alias_name":"`+alias+`","preset":"public_chat"}`), &cr)

		var up struct {
			ContentURI string `json:"content_uri"`
		}
		clientAPI(t, base, tok, "POST", "/_matrix/media/v3/upload?filename=it.txt", "text/plain", []byte("hello"), &up)
		msg, _ := json.Marshal(map[string]any{"msgtype": "m.file", "body": "it.txt", "url": up.ContentURI})
		clientAPI(t, base, tok, "PUT", "/_matrix/client/v3/rooms/"+cr.RoomID+"/send/m.room.message/txn"+alias, "application/json", msg, nil)

		eventually(t, "room in list", func() bool {
			l, err := c.Rooms.List(ctx, &ListRoomsOptions{SearchTerm: alias})
			return err == nil && len(l.Rooms) == 1 && l.Rooms[0].RoomID == cr.RoomID
		})
		d, err := c.Rooms.Get(ctx, cr.RoomID)
		if err != nil || d.Name != "Integration" || !strings.HasPrefix(d.CanonicalAlias, "#"+alias) {
			t.Fatalf("details: %+v %v", d, err)
		}
		members, err := c.Rooms.Members(ctx, cr.RoomID)
		if err != nil || !slices.Contains(members, who.UserID) {
			t.Fatalf("members: %v %v", members, err)
		}
		if st, err := c.Rooms.State(ctx, cr.RoomID); err != nil || len(st) == 0 {
			t.Fatalf("state: %d %v", len(st), err)
		}
		// Join by alias exercises '#' escaping.
		if id, err := c.Rooms.JoinUser(ctx, d.CanonicalAlias, who.UserID); err != nil || id != cr.RoomID {
			t.Fatalf("join by alias: %q %v", id, err)
		}
		// server_name is accepted; Synapse ignores it for rooms it's already in.
		if id, err := c.Rooms.JoinUser(ctx, cr.RoomID, who.UserID, server); err != nil || id != cr.RoomID {
			t.Fatalf("join with via: %q %v", id, err)
		}

		srv, mid, err := ParseMXC(up.ContentURI)
		if err != nil {
			t.Fatal(err)
		}
		info, err := c.Media.Info(ctx, srv, mid)
		if err != nil || info.MediaLength != 5 {
			t.Fatalf("media info: %+v %v", info, err)
		}
		rm, err := c.Media.InRoom(ctx, cr.RoomID)
		if err != nil || !slices.Contains(rm.Local, up.ContentURI) {
			t.Fatalf("room media: %+v %v", rm, err)
		}
		if err := c.Media.Quarantine(ctx, srv, mid); err != nil {
			t.Fatal(err)
		}
		if info, _ := c.Media.Info(ctx, srv, mid); info == nil || info.QuarantinedBy == "" {
			t.Errorf("not quarantined: %+v", info)
		}
		if err := c.Media.Unquarantine(ctx, srv, mid); err != nil {
			t.Fatal(err)
		}
		eventually(t, "quarantine changes", func() bool {
			var on, off bool
			for ch, err := range c.Media.AllQuarantineChanges(ctx, 0) {
				if err != nil {
					t.Fatal(err)
				}
				if ch.MediaID == mid && ch.Origin == srv {
					if ch.Quarantined {
						on = true
					} else if on {
						off = true
					}
				}
			}
			return on && off
		})
		if p, err := c.Media.QuarantineChanges(ctx, 0); err != nil || p.NextBatch <= 0 {
			t.Fatalf("quarantine changes page: %+v %v", p, err)
		}
		ml, err := c.Users.Media(ctx, who.UserID, &ListUserMediaOptions{Limit: 10})
		if err != nil || ml.Total < 1 {
			t.Fatalf("user media: %+v %v", ml, err)
		}
		del, err := c.Media.Delete(ctx, srv, mid)
		if err != nil || del.Total != 1 {
			t.Fatalf("delete media: %+v %v", del, err)
		}

		if err := c.Rooms.SetBlocked(ctx, cr.RoomID, true); err != nil {
			t.Fatal(err)
		}
		if b, err := c.Rooms.BlockStatus(ctx, cr.RoomID); err != nil || !b.Block {
			t.Fatalf("block status: %+v %v", b, err)
		}
		if err := c.Rooms.SetBlocked(ctx, cr.RoomID, false); err != nil {
			t.Fatal(err)
		}

		// Purge history: everything before a cutoff, then poll it to the end.
		for i := 0; i < 3; i++ {
			clientAPI(t, base, tok, "PUT", fmt.Sprintf("/_matrix/client/v3/rooms/%s/send/m.room.message/old%d%s", cr.RoomID, i, alias),
				"application/json", []byte(`{"msgtype":"m.text","body":"old"}`), nil)
		}
		time.Sleep(50 * time.Millisecond)
		var sent struct {
			EventID string `json:"event_id"`
		}
		clientAPI(t, base, tok, "PUT", "/_matrix/client/v3/rooms/"+cr.RoomID+"/send/m.room.message/new"+alias,
			"application/json", []byte(`{"msgtype":"m.text","body":"new"}`), &sent)
		// Take the cutoff from the server's clock, not ours: everything before "new".
		var ev struct {
			OriginServerTS int64 `json:"origin_server_ts"`
		}
		clientAPI(t, base, tok, "GET", "/_matrix/client/v3/rooms/"+cr.RoomID+"/event/"+url.PathEscape(sent.EventID), "application/json", nil, &ev)
		cutoff := ev.OriginServerTS
		purgeID, err := c.Rooms.PurgeHistory(ctx, cr.RoomID, PurgeHistoryRequest{PurgeUpToTS: cutoff, DeleteLocalEvents: true})
		if err != nil || purgeID == "" {
			t.Fatalf("purge history: %q %v", purgeID, err)
		}
		var ps *PurgeStatus
		eventually(t, "history purge", func() bool {
			ps, err = c.Rooms.PurgeHistoryStatus(ctx, purgeID)
			return err == nil && ps.Done()
		})
		if ps.Status != PurgeStatusComplete {
			t.Errorf("purge status: %+v", ps)
		}
		var page struct {
			Chunk []struct {
				Content struct {
					Body string `json:"body"`
				} `json:"content"`
			} `json:"chunk"`
		}
		clientAPI(t, base, tok, "GET", "/_matrix/client/v3/rooms/"+cr.RoomID+"/messages?dir=b&limit=100", "application/json", nil, &page)
		var bodies []string
		for _, e := range page.Chunk {
			if e.Content.Body != "" {
				bodies = append(bodies, e.Content.Body)
			}
		}
		if slices.Contains(bodies, "old") || !slices.Contains(bodies, "new") {
			t.Errorf("messages after purge: %q", bodies)
		}
		if _, err := c.Rooms.PurgeHistoryStatus(ctx, "no-such-purge"); !IsNotFound(err) {
			t.Errorf("unknown purge id: %v", err)
		}

		delID, err := c.Rooms.Delete(ctx, cr.RoomID, DeleteRoomRequest{})
		if err != nil || delID == "" {
			t.Fatalf("delete room: %q %v", delID, err)
		}
		var st *DeleteStatus
		eventually(t, "room deletion", func() bool {
			st, err = c.Rooms.DeleteStatus(ctx, delID)
			return err == nil && st.Done()
		})
		if st.Status != DeleteStatusComplete || !slices.Contains(st.ShutdownRoom.KickedUsers, who.UserID) {
			t.Errorf("delete status: %+v", st)
		}
		if _, err := c.Rooms.Get(ctx, cr.RoomID); !IsNotFound(err) {
			t.Errorf("room still there: %v", err)
		}
	})

	t.Run("reports", func(t *testing.T) {
		// bad sends a message in a public room; the admin reports the message and bad.
		bad := fmt.Sprintf("@rep%d:%s", time.Now().UnixNano(), server)
		if _, _, err := c.Users.Put(ctx, bad, UserUpdate{}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Users.Deactivate(context.Background(), bad, true) })
		var login struct {
			AccessToken string `json:"access_token"`
		}
		if err := c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/users/"+seg(bad)+"/login", nil, map[string]any{}, &login); err != nil {
			t.Fatal(err)
		}
		var cr struct {
			RoomID string `json:"room_id"`
		}
		clientAPI(t, base, tok, "POST", "/_matrix/client/v3/createRoom", "application/json",
			[]byte(`{"name":"Reported","preset":"public_chat"}`), &cr)
		t.Cleanup(func() { c.Rooms.Delete(context.Background(), cr.RoomID, DeleteRoomRequest{}) })
		clientAPI(t, base, login.AccessToken, "POST", "/_matrix/client/v3/join/"+url.PathEscape(cr.RoomID), "application/json", []byte(`{}`), nil)
		var sent struct {
			EventID string `json:"event_id"`
		}
		clientAPI(t, base, login.AccessToken, "PUT", "/_matrix/client/v3/rooms/"+url.PathEscape(cr.RoomID)+"/send/m.room.message/rep1",
			"application/json", []byte(`{"msgtype":"m.text","body":"buy cheap stuff"}`), &sent)
		clientAPI(t, base, tok, "POST", "/_matrix/client/v3/rooms/"+url.PathEscape(cr.RoomID)+"/report/"+url.PathEscape(sent.EventID),
			"application/json", []byte(`{"reason":"spam","score":-80}`), nil)

		// The list joins room stats, which Synapse fills in the background.
		var l *EventReportList
		var err error
		eventually(t, "event report listed", func() bool {
			l, err = c.EventReports.List(ctx, &ListEventReportsOptions{RoomID: cr.RoomID, EventSender: bad})
			return err == nil && len(l.Reports) == 1 && l.Reports[0].Name == "Reported"
		})
		if l.Total != 1 {
			t.Fatalf("list: %+v", l)
		}
		r := l.Reports[0]
		if r.EventID != sent.EventID || r.UserID != who.UserID || r.Sender != bad || r.Reason != "spam" ||
			r.Score == nil || *r.Score != -80 || r.Name != "Reported" || r.ReceivedTS == 0 {
			t.Errorf("report: %+v", r)
		}
		var n int
		for got, err := range c.EventReports.All(ctx, &ListEventReportsOptions{Limit: 1, EventSender: bad}) {
			if err != nil {
				t.Fatal(err)
			}
			if got.ID == r.ID {
				n++
			}
		}
		if n != 1 {
			t.Errorf("All saw the report %d times", n)
		}
		d, err := c.EventReports.Get(ctx, r.ID)
		if err != nil || d.ID != r.ID || !strings.Contains(string(d.Event), "buy cheap stuff") {
			t.Fatalf("get: %+v %s %v", d, d.Event, err)
		}
		if err := c.EventReports.Delete(ctx, r.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := c.EventReports.Get(ctx, r.ID); !IsNotFound(err) {
			t.Errorf("report still there: %v", err)
		}
		if err := c.EventReports.Delete(ctx, r.ID); !IsNotFound(err) {
			t.Errorf("second delete: %v", err)
		}

	})

	t.Run("user reports", func(t *testing.T) {
		if _, err := c.UserReports.List(ctx, &ListUserReportsOptions{Limit: 1}); HasErrCode(err, ErrCodeUnrecognized) {
			t.Skip("user reports need Synapse 1.152+")
		}
		bad := fmt.Sprintf("@urep%d:%s", time.Now().UnixNano(), server)
		if _, _, err := c.Users.Put(ctx, bad, UserUpdate{}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Users.Deactivate(context.Background(), bad, true) })
		clientAPI(t, base, tok, "POST", "/_matrix/client/v3/users/"+url.PathEscape(bad)+"/report",
			"application/json", []byte(`{"reason":"spam account"}`), nil)
		ul, err := c.UserReports.List(ctx, &ListUserReportsOptions{TargetUserID: bad})
		if err != nil || ul.Total != 1 || len(ul.Reports) != 1 {
			t.Fatalf("user reports: %+v %v", ul, err)
		}
		ur := ul.Reports[0]
		if ur.TargetUserID != bad || ur.UserID != who.UserID || ur.Reason != "spam account" || ur.ReceivedTS == 0 {
			t.Errorf("user report: %+v", ur)
		}
		if got, err := c.UserReports.Get(ctx, ur.ID); err != nil || *got != ur {
			t.Errorf("user report get: %+v %v", got, err)
		}
		if err := c.UserReports.Delete(ctx, ur.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := c.UserReports.Get(ctx, ur.ID); !IsNotFound(err) {
			t.Errorf("user report still there: %v", err)
		}
	})

	t.Run("federation", func(t *testing.T) {
		// A key query for a user on a server that doesn't resolve fails at
		// once and puts that server into backoff, which gives us a
		// destination to look at and reset without a second homeserver.
		dead := fmt.Sprintf("it%d.invalid", time.Now().UnixNano())
		clientAPI(t, base, tok, "POST", "/_matrix/client/v3/keys/query", "application/json",
			[]byte(`{"device_keys":{"@x:`+dead+`":[]}}`), nil)
		var d *Destination
		eventually(t, "backoff for "+dead, func() bool {
			var err error
			d, err = c.Federation.GetDestination(ctx, dead)
			return err == nil && d.Failing()
		})
		if d.Destination != dead || d.RetryInterval <= 0 || d.FailureTS == nil {
			t.Errorf("destination = %+v", d)
		}
		l, err := c.Federation.ListDestinations(ctx, &ListDestinationsOptions{Destination: dead[:len(dead)-8]})
		if err != nil || l.Total != 1 || len(l.Destinations) != 1 || l.Destinations[0].Destination != dead {
			t.Fatalf("filtered list: %+v %v", l, err)
		}
		found := false
		for x, err := range c.Federation.AllDestinations(ctx, &ListDestinationsOptions{Limit: 1, OrderBy: DestinationOrderFailureTS, Dir: "b"}) {
			if err != nil {
				t.Fatal(err)
			}
			found = found || x.Destination == dead
		}
		if !found {
			t.Errorf("%s missing from AllDestinations", dead)
		}
		rl, err := c.Federation.ListDestinationRooms(ctx, dead, nil)
		if err != nil || rl.Total != 0 || len(rl.Rooms) != 0 {
			t.Errorf("rooms: %+v %v", rl, err)
		}
		if err := c.Federation.ResetConnection(ctx, dead); err != nil {
			t.Fatal(err)
		}
		if d, err := c.Federation.GetDestination(ctx, dead); err != nil || d.Failing() || d.FailureTS != nil {
			t.Errorf("after reset: %+v %v", d, err)
		}
		// Nothing is queued for the dead server, so the reset doesn't make it
		// fail again and a second reset has nothing to clear.
		if err := c.Federation.ResetConnection(ctx, dead); !HasErrCode(err, ErrCodeUnknown) {
			t.Errorf("second reset: %v", err)
		}
		unknown := fmt.Sprintf("never%d.invalid", time.Now().UnixNano())
		if _, err := c.Federation.GetDestination(ctx, unknown); !IsNotFound(err) {
			t.Errorf("unknown destination: %v", err)
		}
		if _, err := c.Federation.ListDestinationRooms(ctx, unknown, nil); !IsNotFound(err) {
			t.Errorf("unknown destination rooms: %v", err)
		}
		if err := c.Federation.ResetConnection(ctx, unknown); !IsNotFound(err) {
			t.Errorf("unknown destination reset: %v", err)
		}
	})

	t.Run("moderation", func(t *testing.T) {
		// sp posts in a public room, gets suspended, rate limited and
		// redacted; the lookups and statistics use the same account.
		n := time.Now().UnixNano()
		sp := fmt.Sprintf("@mod%d:%s", n, server)
		email := fmt.Sprintf("mod%d@example.test", n)
		extID := fmt.Sprintf("sub/%d:x@y", n) // '/' and '@' must survive escaping
		if _, _, err := c.Users.Put(ctx, sp, UserUpdate{
			Threepids:   &[]Threepid{{Medium: "email", Address: email}},
			ExternalIDs: &[]ExternalID{{AuthProvider: "oidc-it", ExternalID: extID}},
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Users.Deactivate(context.Background(), sp, true) })

		if id, err := c.Users.FindByThreepid(ctx, "email", email); err != nil || id != sp {
			t.Errorf("FindByThreepid = %q, %v", id, err)
		}
		if _, err := c.Users.FindByThreepid(ctx, "email", "nobody-"+email); !IsNotFound(err) {
			t.Errorf("FindByThreepid unknown: %v", err)
		}
		if id, err := c.Users.FindByExternalID(ctx, "oidc-it", extID); err != nil || id != sp {
			t.Errorf("FindByExternalID = %q, %v", id, err)
		}
		if _, err := c.Users.FindByExternalID(ctx, "oidc-it", extID+"-nope"); !IsNotFound(err) {
			t.Errorf("FindByExternalID unknown: %v", err)
		}

		if err := c.Users.SetSuspended(ctx, sp, true); err != nil {
			t.Fatal(err)
		}
		if u, err := c.Users.Get(ctx, sp); err != nil || !u.Suspended {
			t.Errorf("after suspend: %+v %v", u, err)
		}
		if err := c.Users.SetSuspended(ctx, sp, false); err != nil {
			t.Fatal(err)
		}
		if u, err := c.Users.Get(ctx, sp); err != nil || u.Suspended {
			t.Errorf("after unsuspend: %+v %v", u, err)
		}

		if o, err := c.Users.RatelimitOverride(ctx, sp); err != nil || o != nil {
			t.Errorf("fresh override = %+v, %v", o, err)
		}
		if o, err := c.Users.SetRatelimitOverride(ctx, sp, RatelimitOverride{MessagesPerSecond: 3, BurstCount: 7}); err != nil || *o != (RatelimitOverride{3, 7}) {
			t.Errorf("set override = %+v, %v", o, err)
		}
		if _, err := c.Users.SetRatelimitOverride(ctx, sp, RatelimitOverride{}); err != nil {
			t.Fatal(err)
		}
		if o, err := c.Users.RatelimitOverride(ctx, sp); err != nil || o == nil || *o != (RatelimitOverride{}) {
			t.Errorf("zero override = %+v, %v", o, err)
		}
		if err := c.Users.DeleteRatelimitOverride(ctx, sp); err != nil {
			t.Fatal(err)
		}
		if o, err := c.Users.RatelimitOverride(ctx, sp); err != nil || o != nil {
			t.Errorf("deleted override = %+v, %v", o, err)
		}

		var login struct {
			AccessToken string `json:"access_token"`
		}
		if err := c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/users/"+seg(sp)+"/login", nil, map[string]any{}, &login); err != nil {
			t.Fatal(err)
		}
		var up struct {
			ContentURI string `json:"content_uri"`
		}
		clientAPI(t, base, login.AccessToken, "POST", "/_matrix/media/v3/upload?filename=mod.txt", "text/plain", []byte("12345"), &up)
		local := sp[1:strings.Index(sp, ":")]
		eventually(t, "media statistics for "+sp, func() bool {
			l, err := c.Statistics.UsersMedia(ctx, &UserMediaStatsOptions{SearchTerm: local})
			return err == nil && l.Total == 1 && len(l.Users) == 1 && l.Users[0].UserID == sp &&
				l.Users[0].MediaCount == 1 && l.Users[0].MediaLength == 5
		})
		seen := 0
		for _, err := range c.Statistics.AllUsersMedia(ctx, &UserMediaStatsOptions{Limit: 1}) {
			if err != nil {
				t.Fatal(err)
			}
			seen++
		}
		if seen == 0 {
			t.Error("AllUsersMedia returned nothing")
		}
		if rooms, err := c.Statistics.LargestRooms(ctx); os.Getenv("SYNAPSE_DB") == "postgres" {
			if err != nil {
				t.Errorf("LargestRooms on postgres: %v", err)
			}
		} else if os.Getenv("SYNAPSE_DB") == "sqlite" && err == nil {
			t.Errorf("LargestRooms on sqlite should fail, got %+v", rooms)
		}

		var cr struct {
			RoomID string `json:"room_id"`
		}
		clientAPI(t, base, tok, "POST", "/_matrix/client/v3/createRoom", "application/json",
			[]byte(`{"name":"Moderation","preset":"public_chat"}`), &cr)
		t.Cleanup(func() { c.Rooms.Delete(context.Background(), cr.RoomID, DeleteRoomRequest{}) })
		clientAPI(t, base, login.AccessToken, "POST", "/_matrix/client/v3/join/"+url.PathEscape(cr.RoomID), "application/json", []byte(`{}`), nil)
		var sent struct {
			EventID string `json:"event_id"`
		}
		clientAPI(t, base, login.AccessToken, "PUT", "/_matrix/client/v3/rooms/"+url.PathEscape(cr.RoomID)+"/send/m.room.message/mod1",
			"application/json", []byte(`{"msgtype":"m.text","body":"buy cheap stuff"}`), &sent)

		ev, err := c.Rooms.FetchEvent(ctx, sent.EventID)
		if err != nil {
			t.Fatal(err)
		}
		var before struct {
			Sender  string         `json:"sender"`
			Content map[string]any `json:"content"`
		}
		if err := json.Unmarshal(ev, &before); err != nil || before.Sender != sp || before.Content["body"] != "buy cheap stuff" {
			t.Errorf("fetched event = %s, %v", ev, err)
		}
		if _, err := c.Rooms.FetchEvent(ctx, "$nope"+fmt.Sprint(n)); !IsNotFound(err) {
			t.Errorf("FetchEvent unknown: %v", err)
		}

		redactID, err := c.Users.Redact(ctx, sp, RedactRequest{Rooms: []string{cr.RoomID}, Reason: "spam"})
		if err != nil || redactID == "" {
			t.Fatalf("Redact = %q, %v", redactID, err)
		}
		var st *RedactStatus
		eventually(t, "redaction "+redactID, func() bool {
			st, err = c.Users.RedactStatus(ctx, redactID)
			return err == nil && st.Done()
		})
		if st.Status != RedactStatusComplete || len(st.FailedRedactions) != 0 {
			t.Fatalf("redact status = %+v", st)
		}
		// The admin created the room, so the client API shows it the event as
		// members see it now. FetchEvent returns the stored copy instead.
		var after struct {
			Content  map[string]any `json:"content"`
			Unsigned struct {
				RedactedBecause json.RawMessage `json:"redacted_because"`
			} `json:"unsigned"`
		}
		clientAPI(t, base, tok, "GET", "/_matrix/client/v3/rooms/"+url.PathEscape(cr.RoomID)+"/event/"+url.PathEscape(sent.EventID),
			"application/json", nil, &after)
		if len(after.Content) != 0 || len(after.Unsigned.RedactedBecause) == 0 {
			t.Errorf("event not redacted: %+v", after)
		}
		if _, err := c.Users.RedactStatus(ctx, "no-such-redact"); !IsNotFound(err) {
			t.Errorf("RedactStatus unknown: %v", err)
		}

		tasks, err := c.ScheduledTasks.List(ctx, &ScheduledTasksOptions{Actions: []string{"redact_all_events"}, ResourceID: sp})
		if err != nil {
			t.Fatal(err)
		}
		if len(tasks) != 1 || tasks[0].ID != redactID || tasks[0].Status != TaskStatusComplete ||
			tasks[0].ResourceID != sp || tasks[0].TimestampMS == 0 {
			t.Errorf("tasks = %+v", tasks)
		}
		if tasks, err := c.ScheduledTasks.List(ctx, &ScheduledTasksOptions{ResourceID: sp, Statuses: []string{TaskStatusFailed}}); err != nil || len(tasks) != 0 {
			t.Errorf("failed tasks = %+v, %v", tasks, err)
		}
	})

	t.Run("messages and account", func(t *testing.T) {
		// u owns a room inside a space, sends messages, sets account data and
		// a pusher; the admin then reads all of it back.
		n := time.Now().UnixNano()
		u := fmt.Sprintf("@acct%d:%s", n, server)
		if _, _, err := c.Users.Put(ctx, u, UserUpdate{}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Users.Deactivate(context.Background(), u, true) })
		var login struct {
			AccessToken string `json:"access_token"`
		}
		if err := c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/users/"+seg(u)+"/login", nil, map[string]any{}, &login); err != nil {
			t.Fatal(err)
		}
		ut := login.AccessToken
		// Lift u's message rate limit for the burst below.
		if _, err := c.Users.SetRatelimitOverride(ctx, u, RatelimitOverride{}); err != nil {
			t.Fatal(err)
		}

		var room, space struct {
			RoomID string `json:"room_id"`
		}
		clientAPI(t, base, ut, "POST", "/_matrix/client/v3/createRoom", "application/json", []byte(`{"name":"Messages","preset":"private_chat"}`), &room)
		t.Cleanup(func() { c.Rooms.Delete(context.Background(), room.RoomID, DeleteRoomRequest{}) })
		clientAPI(t, base, ut, "POST", "/_matrix/client/v3/createRoom", "application/json",
			[]byte(`{"name":"Space","preset":"private_chat","creation_content":{"type":"m.space"}}`), &space)
		t.Cleanup(func() { c.Rooms.Delete(context.Background(), space.RoomID, DeleteRoomRequest{}) })
		clientAPI(t, base, ut, "PUT", "/_matrix/client/v3/rooms/"+url.PathEscape(space.RoomID)+"/state/m.space.child/"+url.PathEscape(room.RoomID),
			"application/json", []byte(`{"via":["`+server+`"]}`), nil)

		var ids []string
		for i := range 3 {
			var sent struct {
				EventID string `json:"event_id"`
			}
			clientAPI(t, base, ut, "PUT", fmt.Sprintf("/_matrix/client/v3/rooms/%s/send/m.room.message/m%d", url.PathEscape(room.RoomID), i),
				"application/json", []byte(fmt.Sprintf(`{"msgtype":"m.text","body":"msg %d"}`, i)), &sent)
			ids = append(ids, sent.EventID)
		}

		var bodies []string
		filter := map[string]any{"types": []string{"m.room.message"}}
		for ev, err := range c.Rooms.AllMessages(ctx, room.RoomID, &RoomMessagesOptions{Dir: "b", Limit: 2, Filter: filter}) {
			if err != nil {
				t.Fatal(err)
			}
			var e struct {
				Type    string `json:"type"`
				Content struct {
					Body string `json:"body"`
				} `json:"content"`
			}
			if err := json.Unmarshal(ev, &e); err != nil || e.Type != "m.room.message" {
				t.Fatalf("event %s: %v", ev, err)
			}
			bodies = append(bodies, e.Content.Body)
		}
		if strings.Join(bodies, ",") != "msg 2,msg 1,msg 0" {
			t.Errorf("messages = %q", bodies)
		}
		page, err := c.Rooms.Messages(ctx, room.RoomID, &RoomMessagesOptions{Limit: 1})
		if err != nil || len(page.Chunk) != 1 || page.End == "" {
			t.Errorf("first forward page = %+v, %v", page, err)
		}

		ec, err := c.Rooms.EventContext(ctx, room.RoomID, ids[1], &EventContextOptions{Limit: 2, Filter: filter})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(ec.Event), ids[1]) || len(ec.EventsBefore) != 1 || len(ec.EventsAfter) != 1 ||
			!strings.Contains(string(ec.EventsBefore[0]), ids[0]) || !strings.Contains(string(ec.EventsAfter[0]), ids[2]) {
			t.Errorf("context = %+v", ec)
		}
		if _, err := c.Rooms.EventContext(ctx, room.RoomID, "$nope"+fmt.Sprint(n), nil); !IsNotFound(err) {
			t.Errorf("EventContext unknown: %v", err)
		}

		future := time.Now().Add(time.Hour).UnixMilli()
		te, err := c.Rooms.TimestampToEvent(ctx, room.RoomID, future, "b")
		if err != nil || te.EventID != ids[2] || te.OriginServerTS == 0 {
			t.Errorf("TimestampToEvent b = %+v, %v (want %s)", te, err, ids[2])
		}
		if _, err := c.Rooms.TimestampToEvent(ctx, room.RoomID, future, "f"); !IsNotFound(err) {
			t.Errorf("TimestampToEvent f after the last event: %v", err)
		}

		fx, err := c.Rooms.ForwardExtremities(ctx, room.RoomID)
		if err != nil || len(fx) != 1 || fx[0].EventID != ids[2] {
			t.Errorf("forward extremities = %+v, %v", fx, err)
		}
		// With a single extremity there is nothing extra to delete.
		if del, err := c.Rooms.DeleteForwardExtremities(ctx, room.RoomID); err != nil || del != 0 {
			t.Errorf("DeleteForwardExtremities = %d, %v", del, err)
		}

		var hier []HierarchyRoom
		for r, err := range c.Rooms.AllHierarchy(ctx, space.RoomID, &HierarchyOptions{Limit: 1}) {
			if err != nil {
				t.Fatal(err)
			}
			hier = append(hier, r)
		}
		if len(hier) != 2 || hier[0].RoomID != space.RoomID || hier[0].RoomType != "m.space" || len(hier[0].ChildrenState) != 1 ||
			hier[1].RoomID != room.RoomID || hier[1].Name != "Messages" {
			t.Errorf("hierarchy = %+v", hier)
		}
		zero := 0
		if h, err := c.Rooms.Hierarchy(ctx, space.RoomID, &HierarchyOptions{MaxDepth: &zero}); err != nil || len(h.Rooms) != 1 {
			t.Errorf("hierarchy depth 0 = %+v, %v", h, err)
		}

		if m, err := c.Users.Memberships(ctx, u); err != nil || m[room.RoomID] != "join" || m[space.RoomID] != "join" {
			t.Errorf("memberships = %v, %v", m, err)
		}

		clientAPI(t, base, ut, "PUT", "/_matrix/client/v3/user/"+url.PathEscape(u)+"/account_data/org.example.it", "application/json", []byte(`{"n":1}`), nil)
		clientAPI(t, base, ut, "PUT", "/_matrix/client/v3/user/"+url.PathEscape(u)+"/rooms/"+url.PathEscape(room.RoomID)+"/account_data/org.example.room",
			"application/json", []byte(`{"r":true}`), nil)
		ad, err := c.Users.AccountData(ctx, u)
		if err != nil || string(ad.Global["org.example.it"]) != `{"n":1}` || string(ad.Rooms[room.RoomID]["org.example.room"]) != `{"r":true}` {
			t.Errorf("account data = %+v, %v", ad, err)
		}

		if ps, err := c.Users.Pushers(ctx, u); err != nil || len(ps) != 0 {
			t.Errorf("pushers before = %+v, %v", ps, err)
		}
		clientAPI(t, base, ut, "POST", "/_matrix/client/v3/pushers/set", "application/json", []byte(`{"kind":"http","app_id":"org.example.it",
			"app_display_name":"IT","device_display_name":"ci","pushkey":"pk1","lang":"en",
			"data":{"url":"https://push.example.com/_matrix/push/v1/notify","format":"event_id_only"}}`), nil)
		ps, err := c.Users.Pushers(ctx, u)
		if err != nil || len(ps) != 1 || ps[0].AppID != "org.example.it" || ps[0].Pushkey != "pk1" || ps[0].Kind != "http" ||
			ps[0].Data.URL != "https://push.example.com/_matrix/push/v1/notify" || ps[0].Data.Format != "event_id_only" || !ps[0].Enabled {
			t.Errorf("pushers = %+v, %v", ps, err)
		}

		dev := fmt.Sprintf("ITDEV%d", n)
		if err := c.Users.CreateDevice(ctx, u, dev); err != nil {
			t.Fatal(err)
		}
		if err := c.Users.CreateDevice(ctx, u, dev); err != nil {
			t.Errorf("CreateDevice again: %v", err)
		}
		if err := c.Users.SetDeviceDisplayName(ctx, u, dev, "bridge"); err != nil {
			t.Fatal(err)
		}
		if d, err := c.Users.Device(ctx, u, dev); err != nil || d.DeviceID != dev || d.DisplayName != "bridge" {
			t.Errorf("device = %+v, %v", d, err)
		}
		if err := c.Users.DeleteDevices(ctx, u, []string{dev, "NOSUCHDEVICE"}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Users.Device(ctx, u, dev); !IsNotFound(err) {
			t.Errorf("device after delete: %v", err)
		}
	})

	t.Run("shared secret registration", func(t *testing.T) {
		secret := os.Getenv("SYNAPSE_SHARED_SECRET")
		if secret == "" {
			t.Skip("SYNAPSE_SHARED_SECRET not set")
		}
		n := time.Now().UnixNano()
		pw := fmt.Sprintf("pw-%d", n)
		r := SharedSecretRegistration{Username: fmt.Sprintf("Reg%d", n), Password: pw, DisplayName: "Registered"}
		u, err := RegisterWithSharedSecret(ctx, base, secret, r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Users.Deactivate(context.Background(), u.UserID, true) })
		if want := fmt.Sprintf("@reg%d:%s", n, server); u.UserID != want || u.AccessToken == "" || u.DeviceID == "" {
			t.Fatalf("registered = %s %q (want %s)", u.UserID, u.DeviceID, want)
		}
		var me struct {
			UserID string `json:"user_id"`
		}
		clientAPI(t, base, u.AccessToken, "GET", "/_matrix/client/v3/account/whoami", "application/json", nil, &me)
		if me.UserID != u.UserID {
			t.Errorf("whoami = %s", me.UserID)
		}
		if got, err := c.Users.Get(ctx, u.UserID); err != nil || got.DisplayName != "Registered" || got.Admin {
			t.Errorf("user = %+v, %v", got, err)
		}

		ra := SharedSecretRegistration{Username: fmt.Sprintf("regadm%d", n), Password: pw, Admin: true, UserType: "bot", InhibitLogin: true}
		ua, err := c.Users.RegisterWithSharedSecret(ctx, secret, ra)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Users.Deactivate(context.Background(), ua.UserID, true) })
		if ua.AccessToken != "" || ua.DeviceID != "" {
			t.Errorf("inhibit_login still logged in: device %q", ua.DeviceID)
		}
		if got, err := c.Users.Get(ctx, ua.UserID); err != nil || !got.Admin || got.UserType != "bot" {
			t.Errorf("admin bot = %+v, %v", got, err)
		}

		bad := SharedSecretRegistration{Username: fmt.Sprintf("regbad%d", n), Password: pw}
		_, err = RegisterWithSharedSecret(ctx, base, "wrong-"+secret, bad)
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden {
			t.Errorf("wrong secret: %v", err)
		}
		if err != nil && strings.Contains(err.Error(), secret) {
			t.Error("error leaks the shared secret")
		}
	})
}
