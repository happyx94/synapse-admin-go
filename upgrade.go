package synapseadmin

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
)

// Room version stability values from the capabilities endpoint.
const (
	RoomVersionStable   = "stable"
	RoomVersionUnstable = "unstable"
)

// RoomVersions is the m.room_versions capability: the version new rooms get
// by default and every version the server can create, each marked "stable"
// or "unstable".
type RoomVersions struct {
	Default   string            `json:"default"`
	Available map[string]string `json:"available"`
}

// IsAvailable reports whether the server can create rooms of version v.
func (r *RoomVersions) IsAvailable(v string) bool {
	_, ok := r.Available[v]
	return ok
}

// IsStable reports whether the server marks version v as stable.
func (r *RoomVersions) IsStable(v string) bool {
	return r.Available[v] == RoomVersionStable
}

// Sorted returns the available versions, numeric ones in numeric order
// first, then the rest (such as MSC test versions) alphabetically.
func (r *RoomVersions) Sorted() []string {
	out := make([]string, 0, len(r.Available))
	for v := range r.Available {
		out = append(out, v)
	}
	slices.SortFunc(out, compareRoomVersions)
	return out
}

func compareRoomVersions(a, b string) int {
	na, aok := versionNumber(a)
	nb, bok := versionNumber(b)
	switch {
	case aok && bok && na != nb:
		if na < nb {
			return -1
		}
		return 1
	case aok && !bok:
		return -1
	case !aok && bok:
		return 1
	}
	return strings.Compare(a, b)
}

func versionNumber(s string) (int, bool) {
	if s == "" || len(s) > 6 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// RoomVersions reads the room versions the server supports from the
// client-server capabilities endpoint.
func (s *ServerService) RoomVersions(ctx context.Context) (*RoomVersions, error) {
	var r struct {
		Capabilities struct {
			RoomVersions *RoomVersions `json:"m.room_versions"`
		} `json:"capabilities"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_matrix/client/v3/capabilities", nil, nil, &r); err != nil {
		return nil, err
	}
	if r.Capabilities.RoomVersions == nil {
		return nil, errors.New("synapseadmin: server did not report m.room_versions")
	}
	return r.Capabilities.RoomVersions, nil
}

// WhoAmI returns the user ID the access token belongs to.
func (c *Client) WhoAmI(ctx context.Context) (string, error) {
	var r struct {
		UserID string `json:"user_id"`
	}
	if err := c.Do(ctx, http.MethodGet, "/_matrix/client/v3/account/whoami", nil, nil, &r); err != nil {
		return "", err
	}
	if r.UserID == "" {
		return "", errors.New("synapseadmin: whoami returned no user_id")
	}
	return r.UserID, nil
}

// JoinSelf joins the token's own user to a room through the client-server
// API and returns the room ID. Unlike JoinUser it can accept an invite to a
// private room the admin isn't in yet, such as the one MakeRoomAdmin sends.
// via names servers to join a room ID through when this server isn't in it
// yet. Synapse ignores it for aliases and uses the alias lookup's servers.
// Empty entries are dropped.
func (s *RoomsService) JoinSelf(ctx context.Context, roomIDOrAlias string, via ...string) (string, error) {
	q := viaQuery("via", via)
	var r struct {
		RoomID string `json:"room_id"`
	}
	err := s.c.Do(ctx, http.MethodPost, "/_matrix/client/v3/join/"+seg(roomIDOrAlias), q, map[string]any{}, &r)
	return r.RoomID, err
}

// UpgradeRoomRequest is the body of POST /_matrix/client/v3/rooms/<room_id>/upgrade.
type UpgradeRoomRequest struct {
	// NewVersion is the room version for the replacement room, e.g. "11".
	NewVersion string `json:"new_version"`
	// AdditionalCreators are extra users who become creators of the new
	// room. Servers ignore it for room versions before 12.
	AdditionalCreators []string `json:"additional_creators,omitempty"`
}

// Upgrade replaces a room with a new room of req.NewVersion and returns the
// new room ID. The old room gets an m.room.tombstone pointing at the new one.
//
// Synapse has no admin endpoint for this, so Upgrade calls the client-server
// API as the token's user. That user must be joined to the room and allowed
// to send m.room.tombstone. For a room the admin isn't in, MakeRoomAdmin
// (which needs a local room admin) followed by JoinSelf gets it there first.
// Members are not moved; clients offer to follow the tombstone.
//
// From room version 12 the upgrading user becomes the new room's creator,
// which outranks every power level. List the old owners in
// AdditionalCreators to keep them on top. The server does not refuse a
// downgrade or a second upgrade of a tombstoned room; check first.
func (s *RoomsService) Upgrade(ctx context.Context, roomID string, req UpgradeRoomRequest) (string, error) {
	if req.NewVersion == "" {
		return "", errors.New("synapseadmin: Upgrade needs NewVersion")
	}
	var r struct {
		ReplacementRoom string `json:"replacement_room"`
	}
	err := s.c.Do(ctx, http.MethodPost, "/_matrix/client/v3/rooms/"+seg(roomID)+"/upgrade", nil, req, &r)
	if err != nil {
		return "", err
	}
	if r.ReplacementRoom == "" {
		return "", errors.New("synapseadmin: upgrade response had no replacement_room")
	}
	return r.ReplacementRoom, nil
}
