package synapseadmin

import (
	"context"
	"testing"
)

func TestUsersSuspend(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{"user_@a:example.org_suspended":true}`}, fakeResp{body: `{}`})
	ctx := context.Background()
	if err := c.Users.SetSuspended(ctx, "@a:example.org", true); err != nil {
		t.Fatal(err)
	}
	if err := c.Users.SetSuspended(ctx, "@a:example.org", false); err != nil {
		t.Fatal(err)
	}
	r := ft.reqs[0]
	if r.method != "PUT" || r.uri != "/_synapse/admin/v1/suspend/@a:example.org" || string(r.body) != `{"suspend":true}` {
		t.Errorf("req = %s %s %s", r.method, r.uri, r.body)
	}
	if got := string(ft.reqs[1].body); got != `{"suspend":false}` {
		t.Errorf("unsuspend body = %s", got)
	}
}

func TestUsersRedact(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"redact_id":"rEd1"}`},
		fakeResp{body: `{"redact_id":"rEd2"}`},
		fakeResp{body: `{"status":"complete","failed_redactions":{"$e1":"forbidden"}}`},
		fakeResp{body: `{"status":"active"}`},
	)
	ctx := context.Background()
	id, err := c.Users.Redact(ctx, "@spam:example.org", RedactRequest{})
	if err != nil || id != "rEd1" {
		t.Fatalf("Redact = %q, %v", id, err)
	}
	r := ft.reqs[0]
	if r.method != "POST" || r.uri != "/_synapse/admin/v1/user/@spam:example.org/redact" {
		t.Errorf("req = %s %s", r.method, r.uri)
	}
	// Synapse requires the rooms key; nil must go out as [].
	if got := string(r.body); got != `{"rooms":[]}` {
		t.Errorf("empty body = %s", got)
	}

	after, before := int64(1700000000000), int64(1700000100000)
	if _, err := c.Users.Redact(ctx, "@spam:example.org", RedactRequest{
		Rooms: []string{"!a:example.org"}, Reason: "spam", Limit: 50, UseAdmin: true, AfterTS: &after, BeforeTS: &before,
	}); err != nil {
		t.Fatal(err)
	}
	want := `{"after_ts":1700000000000,"before_ts":1700000100000,"limit":50,"reason":"spam","rooms":["!a:example.org"],"use_admin":true}`
	if got := string(ft.reqs[1].body); got != want {
		t.Errorf("full body = %s", got)
	}

	st, err := c.Users.RedactStatus(ctx, "rEd/1")
	if err != nil {
		t.Fatal(err)
	}
	if ft.reqs[2].uri != "/_synapse/admin/v1/user/redact_status/rEd%2F1" {
		t.Errorf("status uri = %s", ft.reqs[2].uri)
	}
	if !st.Done() || st.Status != RedactStatusComplete || st.FailedRedactions["$e1"] != "forbidden" {
		t.Errorf("status = %+v", st)
	}
	st, err = c.Users.RedactStatus(ctx, "rEd2")
	if err != nil || st.Done() || st.FailedRedactions != nil {
		t.Errorf("active status = %+v, %v", st, err)
	}
}

func TestUsersRatelimitOverride(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{}`},
		fakeResp{body: `{"messages_per_second":0,"burst_count":0}`},
		fakeResp{body: `{"messages_per_second":3,"burst_count":7}`},
		fakeResp{body: `{}`},
	)
	ctx := context.Background()
	o, err := c.Users.RatelimitOverride(ctx, "@b:example.org")
	if err != nil || o != nil {
		t.Fatalf("no override = %+v, %v", o, err)
	}
	// An override of 0/0 turns rate limiting off; it must not read as "none".
	o, err = c.Users.RatelimitOverride(ctx, "@b:example.org")
	if err != nil || o == nil || *o != (RatelimitOverride{}) {
		t.Fatalf("zero override = %+v, %v", o, err)
	}
	o, err = c.Users.SetRatelimitOverride(ctx, "@b:example.org", RatelimitOverride{MessagesPerSecond: 3, BurstCount: 7})
	if err != nil || *o != (RatelimitOverride{3, 7}) {
		t.Fatalf("set = %+v, %v", o, err)
	}
	if err := c.Users.DeleteRatelimitOverride(ctx, "@b:example.org"); err != nil {
		t.Fatal(err)
	}
	const p = "/_synapse/admin/v1/users/@b:example.org/override_ratelimit"
	for i, want := range []string{"GET", "GET", "POST", "DELETE"} {
		if r := ft.reqs[i]; r.method != want || r.uri != p {
			t.Errorf("req %d = %s %s", i, r.method, r.uri)
		}
	}
	if got := string(ft.reqs[2].body); got != `{"messages_per_second":3,"burst_count":7}` {
		t.Errorf("set body = %s", got)
	}
}

func TestUsersFind(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"user_id":"@x:example.org"}`},
		fakeResp{body: `{"user_id":"@y:example.org"}`},
		fakeResp{status: 404, body: `{"errcode":"M_NOT_FOUND","error":"User not found"}`},
	)
	ctx := context.Background()
	if id, err := c.Users.FindByExternalID(ctx, "oidc-github", "sub/1:2@x"); err != nil || id != "@x:example.org" {
		t.Errorf("external = %q, %v", id, err)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v1/auth_providers/oidc-github/users/sub%2F1:2@x" {
		t.Errorf("external uri = %s", got)
	}
	if id, err := c.Users.FindByThreepid(ctx, "email", "a+b@example.org"); err != nil || id != "@y:example.org" {
		t.Errorf("threepid = %q, %v", id, err)
	}
	if got := ft.reqs[1].uri; got != "/_synapse/admin/v1/threepid/email/users/a+b@example.org" {
		t.Errorf("threepid uri = %s", got)
	}
	if _, err := c.Users.FindByThreepid(ctx, "email", "nobody@example.org"); !IsNotFound(err) {
		t.Errorf("missing = %v", err)
	}
}

func TestRoomsFetchEvent(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{"event":{"event_id":"$e","type":"m.room.message","content":{}}}`})
	ev, err := c.Rooms.FetchEvent(context.Background(), "$e")
	if err != nil {
		t.Fatal(err)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v1/fetch_event/$e" {
		t.Errorf("uri = %s", got)
	}
	if got := string(ev); got != `{"event_id":"$e","type":"m.room.message","content":{}}` {
		t.Errorf("event = %s", got)
	}
}

func TestStatisticsUsersMedia(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"users":[{"user_id":"@a:t","displayname":"A","media_count":2,"media_length":134}],"next_token":1,"total":2}`},
		fakeResp{body: `{"users":[{"user_id":"@b:t","displayname":null,"media_count":1,"media_length":5}],"total":2}`},
	)
	var got []UserMediaStats
	for u, err := range c.Statistics.AllUsersMedia(context.Background(), &UserMediaStatsOptions{
		Limit: 1, OrderBy: MediaStatsOrderMediaLength, Dir: "b", FromTS: 10, UntilTS: 20, SearchTerm: "a b",
	}) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, u)
	}
	if len(got) != 2 || got[0] != (UserMediaStats{"@a:t", "A", 2, 134}) || got[1].UserID != "@b:t" || got[1].DisplayName != "" {
		t.Errorf("users = %+v", got)
	}
	want0 := "/_synapse/admin/v1/statistics/users/media?dir=b&from_ts=10&limit=1&order_by=media_length&search_term=a+b&until_ts=20"
	if ft.reqs[0].uri != want0 {
		t.Errorf("uri 0 = %s", ft.reqs[0].uri)
	}
	if want1 := "/_synapse/admin/v1/statistics/users/media?dir=b&from=1&from_ts=10&limit=1&order_by=media_length&search_term=a+b&until_ts=20"; ft.reqs[1].uri != want1 {
		t.Errorf("uri 1 = %s", ft.reqs[1].uri)
	}
}

func TestStatisticsLargestRooms(t *testing.T) {
	c, ft := newTestClient(t, fakeResp{body: `{"rooms":[{"room_id":"!big:t","estimated_size":47325417353}]}`})
	rooms, err := c.Statistics.LargestRooms(context.Background())
	if err != nil || len(rooms) != 1 || rooms[0] != (RoomSize{"!big:t", 47325417353}) {
		t.Fatalf("rooms = %+v, %v", rooms, err)
	}
	if got := ft.reqs[0].uri; got != "/_synapse/admin/v1/statistics/database/rooms" {
		t.Errorf("uri = %s", got)
	}
}

func TestScheduledTasksList(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"scheduled_tasks":[
 {"id":"t1","action":"shutdown_room","status":"complete","timestamp_ms":23423523,"resource_id":"!r","result":{"kicked_users":[]},"error":null},
 {"id":"t2","action":"redact_all_events","status":"failed","timestamp_ms":5,"resource_id":null,"result":null,"error":"boom"}]}`},
		fakeResp{body: `{"scheduled_tasks":[]}`},
	)
	ctx := context.Background()
	tasks, err := c.ScheduledTasks.List(ctx, &ScheduledTasksOptions{
		Actions:        []string{"shutdown_room", "redact_all_events"},
		ResourceID:     "!r",
		Statuses:       []string{TaskStatusComplete, TaskStatusFailed},
		MaxTimestampMS: 99,
	})
	if err != nil || len(tasks) != 2 {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
	want := "/_synapse/admin/v1/scheduled_tasks?action_name=shutdown_room&action_name=redact_all_events&job_status=complete&job_status=failed&max_timestamp=99&resource_id=%21r"
	if got := ft.reqs[0].uri; got != want {
		t.Errorf("uri = %s", got)
	}
	a, b := tasks[0], tasks[1]
	if a.ID != "t1" || a.Status != TaskStatusComplete || a.TimestampMS != 23423523 || a.ResourceID != "!r" ||
		string(a.Result) != `{"kicked_users":[]}` || a.Error != "" {
		t.Errorf("a = %+v", a)
	}
	if b.ResourceID != "" || string(b.Result) != "null" || b.Error != "boom" {
		t.Errorf("b = %+v", b)
	}
	if _, err := c.ScheduledTasks.List(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got := ft.reqs[1].uri; got != "/_synapse/admin/v1/scheduled_tasks" {
		t.Errorf("nil opts uri = %s", got)
	}
}
