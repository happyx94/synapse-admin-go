# synapse-admin-go

[![Go Reference](https://pkg.go.dev/badge/github.com/happyx94/synapse-admin-go.svg)](https://pkg.go.dev/github.com/happyx94/synapse-admin-go)
[![CI](https://github.com/happyx94/synapse-admin-go/actions/workflows/ci.yml/badge.svg)](https://github.com/happyx94/synapse-admin-go/actions/workflows/ci.yml)

Go client for the [Synapse](https://github.com/element-hq/synapse) admin API (`/_synapse/admin`): users, rooms,
media, moderation, registration tokens, statistics and background updates.

synapse-admin-go by Lu Labs, maintained by [@happyx94](https://github.com/happyx94). Not affiliated with or endorsed
by Element or the Matrix.org Foundation.

A lot of Go code around Matrix (bridges, cleanup jobs, SSO provisioning, moderation bots) talks to the Synapse admin
API with hand written structs and string-built URLs. This package is that code written once: typed requests and
responses, path escaping for user IDs and room aliases, pagination as Go iterators, and errors you can check by Matrix
errcode. It has no dependencies outside the standard library.

## Install

```sh
go get github.com/happyx94/synapse-admin-go
```

Needs Go 1.23 or newer (iterators). CI runs the integration suite against Synapse 1.167 on SQLite and Postgres.

## Usage

```go
c, err := synapseadmin.New("https://matrix.example.org", adminToken)
if err != nil {
	log.Fatal(err)
}

// All local users, paging handled for you.
for u, err := range c.Users.All(ctx, nil) {
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(u.Name, u.Admin, u.Deactivated)
}

// Create or update an account. created is true on 201.
pw := "correct horse battery staple"
_, created, err := c.Users.Put(ctx, "@alice:example.org", synapseadmin.UserUpdate{Password: &pw})

// Shut down and purge a room, then poll until it's done.
id, err := c.Rooms.Delete(ctx, "!abc:example.org", synapseadmin.DeleteRoomRequest{Block: true})
for {
	st, err := c.Rooms.DeleteStatus(ctx, id)
	if err != nil || st.Done() {
		break
	}
	time.Sleep(2 * time.Second)
}

// Quarantine an upload by its mxc URI.
server, mediaID, err := synapseadmin.ParseMXC("mxc://example.org/abcdefgh")
err = c.Media.Quarantine(ctx, server, mediaID)

// Clean up after a spammer, then stop them posting.
redactID, err := c.Users.Redact(ctx, "@spam:example.org", synapseadmin.RedactRequest{Reason: "spam"})
st, err := c.Users.RedactStatus(ctx, redactID) // poll until st.Done()
err = c.Users.SetSuspended(ctx, "@spam:example.org", true)

// How many invites did they send in the last day?
n, err := c.Users.SentInviteCount(ctx, "@spam:example.org", time.Now().Add(-24*time.Hour).UnixMilli())

// Read a room's history newest first, only messages.
for ev, err := range c.Rooms.AllMessages(ctx, "!abc:example.org", &synapseadmin.RoomMessagesOptions{
	Dir:    "b",
	Filter: map[string]any{"types": []string{"m.room.message"}},
}) {
	// ev is the raw client event
}
```

### First admin

A fresh server has no admin token yet. `RegisterWithSharedSecret` creates an account with the server's
`registration_shared_secret` instead, the same way `register_new_matrix_user` does:

```go
u, err := synapseadmin.RegisterWithSharedSecret(ctx, "https://matrix.example.org", sharedSecret,
	synapseadmin.SharedSecretRegistration{Username: "admin", Password: pw, Admin: true})
c, err := synapseadmin.New("https://matrix.example.org", u.AccessToken)
```

It does not work when Synapse uses Matrix Authentication Service.

The token must belong to a server admin. Get one by logging in as an admin user, or from Element under Settings > Help &
About. `New` uses `http.DefaultClient`, which has no timeout; pass `synapseadmin.WithHTTPClient` or use contexts with
deadlines.

Responses over 32 MiB fail with `synapseadmin.ErrResponseTooLarge` rather than being cut off. Raise the limit with
`synapseadmin.WithMaxResponseBytes` if you list huge rooms.

### Errors

Failed calls return `*synapseadmin.Error` with the HTTP status, the Matrix `errcode`, the message and, for rate
limits, how long to wait (from `retry_after_ms` or a `Retry-After` header in seconds or as a date):

```go
_, err := c.Users.Get(ctx, "@bob:example.org")
switch {
case synapseadmin.IsNotFound(err):
	// no such user
case synapseadmin.IsForbidden(err):
	// token is not an admin
case synapseadmin.HasErrCode(err, synapseadmin.ErrCodeUnknownToken):
	// token expired or was logged out
}
```

### Partial updates

Update requests send only the fields you set. Where Synapse treats `null` differently from a missing field (a
registration token's use limit, a user's type), use `synapseadmin.Value(x)` or `synapseadmin.Null[T]()`.

### Changing things while you page

`Users.All`, `Users.AllMedia`, `Rooms.All` and the report iterators page by offset. If the loop deletes what it
walks (or deactivates users, which drops them from the default list), later pages shift and items get skipped. Collect
first, then act:

```go
var ids []string
for m, err := range c.Users.AllMedia(ctx, "@spam:example.org", nil) {
	if err != nil {
		log.Fatal(err)
	}
	ids = append(ids, m.MediaID)
}
for _, id := range ids {
	if _, err := c.Media.Delete(ctx, "example.org", id); err != nil {
		log.Fatal(err)
	}
}
```

For one user's media, `Users.DeleteMedia` deletes server side, one page per call (100 by default), so call it until
`Total` is 0.

### Anything not wrapped yet

```go
var out struct {
	Features map[string]bool `json:"features"`
}
err := c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/experimental_features/@alice:example.org", nil, nil, &out)
```

## Coverage

| Area | Calls |
|---|---|
| Users | Get, List/All (OnlyDeactivated uses v3), Put, Deactivate, ResetPassword, IsAdmin/SetAdmin, SetShadowBan, JoinedRooms, Memberships, Devices, Device, CreateDevice, SetDeviceDisplayName, DeleteDevice, DeleteDevices, Pushers, AccountData, Whois, UsernameAvailable, Media/AllMedia, DeleteMedia, SetSuspended, Redact, RedactStatus, RatelimitOverride/SetRatelimitOverride/DeleteRatelimitOverride, FindByThreepid, FindByExternalID, RegisterWithSharedSecret, LoginAs, SentInviteCount and CumulativeJoinedRoomCount (1.122+) |
| Rooms | List/All, Get, Members, State, BlockStatus/SetBlocked, JoinUser, JoinSelf, MakeRoomAdmin, Upgrade, Delete (v2), DeleteStatus, DeleteStatusesForRoom, PurgeHistory, PurgeHistoryStatus, FetchEvent, Messages/AllMessages, EventContext, TimestampToEvent, ForwardExtremities, DeleteForwardExtremities, Hierarchy/AllHierarchy (Synapse 1.142+) |
| Media | Info, InRoom, Quarantine/Unquarantine, QuarantineRoom, QuarantineUser, Protect/Unprotect, Delete, DeleteBefore, PurgeRemoteCache, QuarantineChanges/AllQuarantineChanges (Synapse 1.152+) |
| Registration tokens | List, Get, Create, Update, Delete |
| Background updates | Status, Enabled, SetEnabled, StartJob, StartEventResign (Synapse 1.152+) |
| Event reports | List/All, Get (with the reported event), Delete |
| User reports | List/All, Get, Delete (Synapse 1.152+) |
| Federation | ListDestinations/AllDestinations, GetDestination, ListDestinationRooms/AllDestinationRooms, ResetConnection |
| Statistics | UsersMedia/AllUsersMedia, LargestRooms (Postgres only) |
| Scheduled tasks | List (Synapse 1.130+) |
| Server | Version, RoomVersions, SendNotice, SendNoticeContent |
| Client | WhoAmI |

Synapse has no admin endpoint for room upgrades, so `Rooms.Upgrade` calls the client API as the token's user. The admin has to be in the room with power to send `m.room.tombstone`. From room version 12 whoever upgrades becomes the new room's creator, so pass the old owners as extra creators. For a room the admin isn't in:

```go
// MakeRoomAdmin needs a local room admin and invites the admin to private rooms.
if err := c.Rooms.MakeRoomAdmin(ctx, roomID, ""); err != nil {
	return err
}
if _, err := c.Rooms.JoinSelf(ctx, roomID); err != nil { // accepts that invite
	return err
}
newRoom, err := c.Rooms.Upgrade(ctx, roomID, synapseadmin.UpgradeRoomRequest{
	NewVersion:         "12",
	AdditionalCreators: []string{"@owner:example.org"}, // keep the old owner on top
})
```

Missing something you use? Open an issue or a PR.

## Tests

Unit tests run canned responses through a fake transport, no network needed:

```sh
go test ./...
```

The integration suite runs against a real Synapse. CI starts one in Docker; to run it yourself:

```sh
SYNAPSE_URL=http://127.0.0.1:8008 SYNAPSE_ADMIN_TOKEN=... go test -tags integration ./...
```

Set `SYNAPSE_SHARED_SECRET` too to cover shared-secret registration. It creates and deletes test users, rooms and media, so point it at a throwaway server.

## License

Apache-2.0
