package synapseadmin

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net/http"
	"net/url"
	"strconv"
)

// RoomsService wraps the room admin API.
type RoomsService struct{ c *Client }

// Room is a room as returned by the list and details endpoints.
type Room struct {
	RoomID             string `json:"room_id"`
	Name               string `json:"name"`
	CanonicalAlias     string `json:"canonical_alias"`
	JoinedMembers      int    `json:"joined_members"`
	JoinedLocalMembers int    `json:"joined_local_members"`
	Version            string `json:"version"`
	Creator            string `json:"creator"`
	Encryption         string `json:"encryption"`
	Federatable        bool   `json:"federatable"`
	Public             bool   `json:"public"`
	JoinRules          string `json:"join_rules"`
	GuestAccess        string `json:"guest_access"`
	HistoryVisibility  string `json:"history_visibility"`
	StateEvents        int    `json:"state_events"`
	RoomType           string `json:"room_type"`
}

// RoomDetails adds the fields only GET /_synapse/admin/v1/rooms/<room_id> returns.
type RoomDetails struct {
	Room
	Topic              string `json:"topic"`
	Avatar             string `json:"avatar"`
	JoinedLocalDevices int    `json:"joined_local_devices"`
	Forgotten          bool   `json:"forgotten"`
	Tombstoned         bool   `json:"tombstoned"`
	ReplacementRoom    string `json:"replacement_room"`
}

// RoomList is one page of rooms.
type RoomList struct {
	Rooms      []Room    `json:"rooms"`
	Offset     int       `json:"offset"`
	TotalRooms int       `json:"total_rooms"`
	NextBatch  PageToken `json:"next_batch"`
	PrevBatch  PageToken `json:"prev_batch"`
}

// ListRoomsOptions filters and pages GET /_synapse/admin/v1/rooms.
type ListRoomsOptions struct {
	From  PageToken
	Limit int
	// OrderBy is a field such as "name" (default), "joined_members" or "state_events".
	OrderBy string
	// Dir is "f" (default) or "b".
	Dir string
	// SearchTerm matches room names, alias localparts and room IDs.
	SearchTerm string
	// PublicRooms set to true returns only rooms in the directory, false excludes them.
	PublicRooms *bool
	// EmptyRooms set to true returns only rooms with no joined members, false excludes them.
	EmptyRooms *bool
}

func (o *ListRoomsOptions) query() url.Values {
	q := url.Values{}
	if o == nil {
		return q
	}
	if o.From != "" {
		q.Set("from", string(o.From))
	}
	if o.Limit > 0 {
		q.Set("limit", strconv.Itoa(o.Limit))
	}
	if o.OrderBy != "" {
		q.Set("order_by", o.OrderBy)
	}
	if o.Dir != "" {
		q.Set("dir", o.Dir)
	}
	if o.SearchTerm != "" {
		q.Set("search_term", o.SearchTerm)
	}
	if o.PublicRooms != nil {
		q.Set("public_rooms", boolStr(*o.PublicRooms))
	}
	if o.EmptyRooms != nil {
		q.Set("empty_rooms", boolStr(*o.EmptyRooms))
	}
	return q
}

// List returns one page of rooms.
func (s *RoomsService) List(ctx context.Context, opts *ListRoomsOptions) (*RoomList, error) {
	var l RoomList
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/rooms", opts.query(), nil, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// All iterates over every room matching opts.
//
// Synapse pages rooms by offset, so deleting rooms inside the loop can shift
// later pages and skip rooms. Collect the room IDs first, then delete them.
func (s *RoomsService) All(ctx context.Context, opts *ListRoomsOptions) iter.Seq2[Room, error] {
	return func(yield func(Room, error) bool) {
		o := ListRoomsOptions{}
		if opts != nil {
			o = *opts
		}
		for {
			page, err := s.List(ctx, &o)
			if err != nil {
				yield(Room{}, err)
				return
			}
			for _, r := range page.Rooms {
				if !yield(r, nil) {
					return
				}
			}
			if page.NextBatch == "" || page.NextBatch == o.From || len(page.Rooms) == 0 {
				return
			}
			o.From = page.NextBatch
		}
	}
}

// Get returns the details of one room.
func (s *RoomsService) Get(ctx context.Context, roomID string) (*RoomDetails, error) {
	var r RoomDetails
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/rooms/"+seg(roomID), nil, nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Members returns the user IDs of a room's members.
func (s *RoomsService) Members(ctx context.Context, roomID string) ([]string, error) {
	var r struct {
		Members []string `json:"members"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/rooms/"+seg(roomID)+"/members", nil, nil, &r); err != nil {
		return nil, err
	}
	return r.Members, nil
}

// State returns the room's current state events as raw JSON.
func (s *RoomsService) State(ctx context.Context, roomID string) ([]json.RawMessage, error) {
	var r struct {
		State []json.RawMessage `json:"state"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/rooms/"+seg(roomID)+"/state", nil, nil, &r); err != nil {
		return nil, err
	}
	return r.State, nil
}

// BlockStatus says whether a room is blocked and by whom.
type BlockStatus struct {
	Block  bool   `json:"block"`
	UserID string `json:"user_id"`
}

// BlockStatus reports whether the room is blocked.
func (s *RoomsService) BlockStatus(ctx context.Context, roomID string) (*BlockStatus, error) {
	var b BlockStatus
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/rooms/"+seg(roomID)+"/block", nil, nil, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// SetBlocked blocks or unblocks a room. Blocked rooms cannot be joined by
// local users. The room does not need to be known to the server.
func (s *RoomsService) SetBlocked(ctx context.Context, roomID string, block bool) error {
	return s.c.Do(ctx, http.MethodPut, "/_synapse/admin/v1/rooms/"+seg(roomID)+"/block", nil,
		map[string]any{"block": block}, nil)
}

// JoinUser force-joins a local user to a room. roomIDOrAlias may be a room
// ID or alias. It returns the joined room ID.
//
// If the server is in the room and it isn't public, the token's user must be
// in it too and allowed to invite; Synapse invites the user first.
//
// via names servers to join a room ID through when this server isn't in it
// yet (sent as server_name, which Synapse reads but doesn't document). No
// invite is sent then, so the room must be public or the user already
// invited. Synapse ignores via for aliases and uses the alias lookup's
// servers instead. Empty entries are dropped; use punycode for IDN hosts.
func (s *RoomsService) JoinUser(ctx context.Context, roomIDOrAlias, userID string, via ...string) (string, error) {
	q := viaQuery("server_name", via)
	var r struct {
		RoomID string `json:"room_id"`
	}
	err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/join/"+seg(roomIDOrAlias), q,
		map[string]any{"user_id": userID}, &r)
	return r.RoomID, err
}

// MakeRoomAdmin gives a local user the highest power level in a room, using
// a local room admin to send the event. An empty userID means the caller.
func (s *RoomsService) MakeRoomAdmin(ctx context.Context, roomIDOrAlias, userID string) error {
	body := map[string]any{}
	if userID != "" {
		body["user_id"] = userID
	}
	return s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/rooms/"+seg(roomIDOrAlias)+"/make_room_admin", nil, body, nil)
}

// DeleteRoomRequest is the body of DELETE /_synapse/admin/v2/rooms/<room_id>.
type DeleteRoomRequest struct {
	// NewRoomUserID, when set, creates a new room owned by this user and moves
	// local users there with Message.
	NewRoomUserID string `json:"new_room_user_id,omitempty"`
	RoomName      string `json:"room_name,omitempty"`
	Message       string `json:"message,omitempty"`
	// Block prevents future joins to the room.
	Block bool `json:"block"`
	// Purge removes the room from the database. Nil leaves it to Synapse,
	// which purges by default; point it at false to keep the history.
	Purge      *bool `json:"purge,omitempty"`
	ForcePurge bool  `json:"force_purge,omitempty"`
}

// Delete starts an asynchronous room shutdown and returns its delete ID.
// Poll DeleteStatus until the status is "complete" or "failed".
func (s *RoomsService) Delete(ctx context.Context, roomID string, req DeleteRoomRequest) (string, error) {
	var r struct {
		DeleteID string `json:"delete_id"`
	}
	err := s.c.Do(ctx, http.MethodDelete, "/_synapse/admin/v2/rooms/"+seg(roomID), nil, req, &r)
	return r.DeleteID, err
}

// ShutdownResult describes what a room shutdown did.
type ShutdownResult struct {
	KickedUsers       []string `json:"kicked_users"`
	FailedToKickUsers []string `json:"failed_to_kick_users"`
	LocalAliases      []string `json:"local_aliases"`
	NewRoomID         string   `json:"new_room_id"`
}

// Delete status values.
const (
	DeleteStatusScheduled = "scheduled"
	DeleteStatusActive    = "active"
	DeleteStatusComplete  = "complete"
	DeleteStatusFailed    = "failed"
)

// DeleteStatus is the state of one room deletion.
type DeleteStatus struct {
	DeleteID     string         `json:"delete_id"`
	RoomID       string         `json:"room_id"`
	Status       string         `json:"status"`
	Error        string         `json:"error"`
	ShutdownRoom ShutdownResult `json:"shutdown_room"`
}

// Done reports whether the deletion finished, successfully or not.
func (d *DeleteStatus) Done() bool {
	return d.Status == DeleteStatusComplete || d.Status == DeleteStatusFailed
}

// DeleteStatus returns the state of a deletion by its delete ID.
func (s *RoomsService) DeleteStatus(ctx context.Context, deleteID string) (*DeleteStatus, error) {
	var d DeleteStatus
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v2/rooms/delete_status/"+seg(deleteID), nil, nil, &d); err != nil {
		return nil, err
	}
	if d.DeleteID == "" {
		d.DeleteID = deleteID
	}
	return &d, nil
}

// DeleteStatusesForRoom returns the deletions Synapse remembers for a room.
func (s *RoomsService) DeleteStatusesForRoom(ctx context.Context, roomID string) ([]DeleteStatus, error) {
	var r struct {
		Results []DeleteStatus `json:"results"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v2/rooms/"+seg(roomID)+"/delete_status", nil, nil, &r); err != nil {
		return nil, err
	}
	return r.Results, nil
}

// PurgeHistoryRequest is the body of POST /_synapse/admin/v1/purge_history/<room_id>.
// Set exactly one of PurgeUpToEventID or PurgeUpToTS. Synapse keeps room
// state and always keeps the most recent message.
type PurgeHistoryRequest struct {
	// PurgeUpToEventID purges events before this one. The event itself, and
	// others at the same depth, are kept.
	PurgeUpToEventID string `json:"purge_up_to_event_id,omitempty"`
	// PurgeUpToTS purges events received before this Unix timestamp in
	// milliseconds. Synapse may answer 404 when the room has no events that old.
	PurgeUpToTS int64 `json:"purge_up_to_ts,omitempty"`
	// DeleteLocalEvents also purges events sent by local users. By default
	// they are kept, since they may be the only copy.
	DeleteLocalEvents bool `json:"delete_local_events,omitempty"`
}

// PurgeHistory starts purging old events from a room and returns a purge ID
// for PurgeHistoryStatus. It returns an error without calling Synapse unless
// exactly one of req.PurgeUpToEventID and req.PurgeUpToTS is set.
func (s *RoomsService) PurgeHistory(ctx context.Context, roomID string, req PurgeHistoryRequest) (string, error) {
	switch {
	case req.PurgeUpToEventID != "" && req.PurgeUpToTS != 0:
		return "", errors.New("synapseadmin: set PurgeUpToEventID or PurgeUpToTS, not both")
	case req.PurgeUpToEventID == "" && req.PurgeUpToTS <= 0:
		return "", errors.New("synapseadmin: PurgeHistory needs PurgeUpToEventID or a positive PurgeUpToTS")
	}
	var r struct {
		PurgeID string `json:"purge_id"`
	}
	err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/purge_history/"+seg(roomID), nil, req, &r)
	return r.PurgeID, err
}

// Purge status values.
const (
	PurgeStatusActive   = "active"
	PurgeStatusComplete = "complete"
	PurgeStatusFailed   = "failed"
)

// PurgeStatus is the state of a history purge. Status is one of the
// PurgeStatus constants; Error is set when it failed.
type PurgeStatus struct {
	Status string `json:"status"`
	Error  string `json:"error"`
}

// Done reports whether the purge finished, successfully or not.
func (p *PurgeStatus) Done() bool {
	return p.Status == PurgeStatusComplete || p.Status == PurgeStatusFailed
}

// PurgeHistoryStatus returns the state of a purge started by PurgeHistory.
// Synapse forgets finished purges after a while and answers 404 for them.
func (s *RoomsService) PurgeHistoryStatus(ctx context.Context, purgeID string) (*PurgeStatus, error) {
	var r PurgeStatus
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/purge_history_status/"+seg(purgeID), nil, nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// viaQuery builds the join servers query, dropping empty entries.
func viaQuery(key string, via []string) url.Values {
	var hosts []string
	for _, h := range via {
		if h != "" {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		return nil
	}
	return url.Values{key: hosts}
}
