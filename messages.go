package synapseadmin

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"net/http"
	"net/url"
	"strconv"
)

// RoomMessages is one page of GET /_synapse/admin/v1/rooms/<room_id>/messages.
// Events are left as raw JSON in the client event format.
type RoomMessages struct {
	Chunk []json.RawMessage `json:"chunk"`
	// Start is the token for the start of Chunk.
	Start string `json:"start"`
	// End is the token to pass as From for the next page. It is empty when
	// there are no more events. An empty Chunk with a non-empty End does not
	// mean the room is done.
	End string `json:"end"`
	// State holds state events needed to show Chunk, when lazy loading
	// members through the filter.
	State []json.RawMessage `json:"state"`
}

// RoomMessagesOptions pages and filters room messages.
type RoomMessagesOptions struct {
	// From is a pagination token. Empty starts at the beginning of the room
	// with Dir "f", or at the end with Dir "b".
	From string
	// To stops pagination at this token.
	To string
	// Limit is the page size. Synapse defaults to 10.
	Limit int
	// Dir is "f" (oldest first, the default) or "b" (newest first).
	Dir string
	// Filter is a Matrix RoomEventFilter, such as
	// map[string]any{"types": []string{"m.room.message"}}. It is sent as JSON.
	Filter any
}

func (o *RoomMessagesOptions) query() (url.Values, error) {
	q := url.Values{}
	if o == nil {
		return q, nil
	}
	if o.From != "" {
		q.Set("from", o.From)
	}
	if o.To != "" {
		q.Set("to", o.To)
	}
	if o.Limit > 0 {
		q.Set("limit", strconv.Itoa(o.Limit))
	}
	if o.Dir != "" {
		q.Set("dir", o.Dir)
	}
	return q, setFilter(q, o.Filter)
}

func setFilter(q url.Values, filter any) error {
	if filter == nil {
		return nil
	}
	b, err := json.Marshal(filter)
	if err != nil {
		return fmt.Errorf("synapseadmin: encode filter: %w", err)
	}
	if string(b) != "null" {
		q.Set("filter", string(b))
	}
	return nil
}

// Messages returns one page of a room's events, including rooms the admin
// is not in.
func (s *RoomsService) Messages(ctx context.Context, roomID string, opts *RoomMessagesOptions) (*RoomMessages, error) {
	q, err := opts.query()
	if err != nil {
		return nil, err
	}
	var m RoomMessages
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/rooms/"+seg(roomID)+"/messages", q, nil, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// AllMessages iterates over a room's events, fetching pages as needed. It
// stops when Synapse returns no End token. Iteration stops after the first
// error, which is yielded with a nil event.
func (s *RoomsService) AllMessages(ctx context.Context, roomID string, opts *RoomMessagesOptions) iter.Seq2[json.RawMessage, error] {
	return func(yield func(json.RawMessage, error) bool) {
		o := RoomMessagesOptions{}
		if opts != nil {
			o = *opts
		}
		for {
			page, err := s.Messages(ctx, roomID, &o)
			if err != nil {
				yield(nil, err)
				return
			}
			for _, ev := range page.Chunk {
				if !yield(ev, nil) {
					return
				}
			}
			if page.End == "" || page.End == o.From {
				return
			}
			o.From = page.End
		}
	}
}

// EventContext is an event with the events around it, as returned by
// GET /_synapse/admin/v1/rooms/<room_id>/context/<event_id>.
type EventContext struct {
	Event        json.RawMessage   `json:"event"`
	EventsBefore []json.RawMessage `json:"events_before"`
	EventsAfter  []json.RawMessage `json:"events_after"`
	State        []json.RawMessage `json:"state"`
	// Start and End are pagination tokens for Messages, backwards from the
	// first event before and forwards from the last event after.
	Start string `json:"start"`
	End   string `json:"end"`
}

// EventContextOptions limits and filters the events returned around an event.
type EventContextOptions struct {
	// Limit is the total number of events before and after. Synapse
	// defaults to 10.
	Limit int
	// Filter is a Matrix RoomEventFilter applied to the surrounding events.
	Filter any
}

// EventContext returns an event and the events just before and after it,
// for looking into an abuse report. It fails with M_NOT_FOUND if the event
// does not exist.
func (s *RoomsService) EventContext(ctx context.Context, roomID, eventID string, opts *EventContextOptions) (*EventContext, error) {
	q := url.Values{}
	if opts != nil {
		if opts.Limit > 0 {
			q.Set("limit", strconv.Itoa(opts.Limit))
		}
		if err := setFilter(q, opts.Filter); err != nil {
			return nil, err
		}
	}
	var ec EventContext
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/rooms/"+seg(roomID)+"/context/"+seg(eventID), q, nil, &ec); err != nil {
		return nil, err
	}
	return &ec, nil
}

// TimestampEvent is the event closest to a point in time.
type TimestampEvent struct {
	EventID        string `json:"event_id"`
	OriginServerTS int64  `json:"origin_server_ts"`
}

// TimestampToEvent finds the event closest to ts (Unix milliseconds) in
// direction dir, "f" (at or after ts, the default when empty) or "b" (at or
// before). Use it to start Messages from a date. It fails with M_NOT_FOUND
// when there is no event in that direction.
func (s *RoomsService) TimestampToEvent(ctx context.Context, roomID string, ts int64, dir string) (*TimestampEvent, error) {
	q := url.Values{"ts": {strconv.FormatInt(ts, 10)}}
	if dir != "" {
		q.Set("dir", dir)
	}
	var e TimestampEvent
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/rooms/"+seg(roomID)+"/timestamp_to_event", q, nil, &e); err != nil {
		return nil, err
	}
	return &e, nil
}

// ForwardExtremity is one forward extremity of a room.
type ForwardExtremity struct {
	EventID    string `json:"event_id"`
	StateGroup int64  `json:"state_group"`
	Depth      int64  `json:"depth"`
	ReceivedTS int64  `json:"received_ts"`
}

// ForwardExtremities lists a room's forward extremities. Many of them slow
// the room down.
func (s *RoomsService) ForwardExtremities(ctx context.Context, roomIDOrAlias string) ([]ForwardExtremity, error) {
	var r struct {
		Results []ForwardExtremity `json:"results"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/rooms/"+seg(roomIDOrAlias)+"/forward_extremities", nil, nil, &r); err != nil {
		return nil, err
	}
	return r.Results, nil
}

// DeleteForwardExtremities deletes the extra forward extremities of a room
// and returns how many were deleted. Synapse warns against running this as
// an automated task; read synapse issue 1760 first.
func (s *RoomsService) DeleteForwardExtremities(ctx context.Context, roomIDOrAlias string) (int, error) {
	var r struct {
		Deleted int `json:"deleted"`
	}
	err := s.c.Do(ctx, http.MethodDelete, "/_synapse/admin/v1/rooms/"+seg(roomIDOrAlias)+"/forward_extremities", nil, nil, &r)
	return r.Deleted, err
}

// HierarchyRoom is one room in a space hierarchy.
type HierarchyRoom struct {
	RoomID           string `json:"room_id"`
	Name             string `json:"name"`
	Topic            string `json:"topic"`
	CanonicalAlias   string `json:"canonical_alias"`
	AvatarURL        string `json:"avatar_url"`
	NumJoinedMembers int    `json:"num_joined_members"`
	JoinRule         string `json:"join_rule"`
	RoomType         string `json:"room_type"`
	WorldReadable    bool   `json:"world_readable"`
	GuestCanJoin     bool   `json:"guest_can_join"`
	// ChildrenState holds the room's m.space.child events.
	ChildrenState []json.RawMessage `json:"children_state"`
}

// RoomHierarchy is one page of a space hierarchy.
type RoomHierarchy struct {
	Rooms []HierarchyRoom `json:"rooms"`
	// NextBatch is the From token for the next page, empty on the last.
	NextBatch string `json:"next_batch"`
}

// HierarchyOptions pages and limits a space hierarchy walk.
type HierarchyOptions struct {
	From string
	// Limit is the page size. Synapse defaults to 50.
	Limit int
	// MaxDepth limits how deep the walk goes: 0 is the root room only, 1
	// adds its children. Nil has no limit.
	MaxDepth *int
}

func (o *HierarchyOptions) query() url.Values {
	q := url.Values{}
	if o == nil {
		return q
	}
	if o.From != "" {
		q.Set("from", o.From)
	}
	if o.Limit > 0 {
		q.Set("limit", strconv.Itoa(o.Limit))
	}
	if o.MaxDepth != nil {
		q.Set("max_depth", strconv.Itoa(*o.MaxDepth))
	}
	return q
}

// Hierarchy returns one page of the rooms in a space, depth first, starting
// with the space itself. It skips the membership check of the client API
// and does not ask other servers about remote rooms. Synapse 1.142 or newer.
func (s *RoomsService) Hierarchy(ctx context.Context, roomID string, opts *HierarchyOptions) (*RoomHierarchy, error) {
	var h RoomHierarchy
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/rooms/"+seg(roomID)+"/hierarchy", opts.query(), nil, &h); err != nil {
		return nil, err
	}
	return &h, nil
}

// AllHierarchy iterates over every room in a space, fetching pages as
// needed. Synapse 1.142 or newer.
func (s *RoomsService) AllHierarchy(ctx context.Context, roomID string, opts *HierarchyOptions) iter.Seq2[HierarchyRoom, error] {
	return func(yield func(HierarchyRoom, error) bool) {
		o := HierarchyOptions{}
		if opts != nil {
			o = *opts
		}
		for {
			page, err := s.Hierarchy(ctx, roomID, &o)
			if err != nil {
				yield(HierarchyRoom{}, err)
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
