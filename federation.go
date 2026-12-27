package synapseadmin

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"net/url"
	"strconv"
)

// FederationService wraps the federation admin API: the servers this one
// talks to, their retry state and the rooms shared with them. Synapse calls
// this API experimental.
type FederationService struct{ c *Client }

// Destination is a remote server and the state of the connection to it.
type Destination struct {
	// Destination is the remote server name, for example "matrix.org".
	Destination string `json:"destination"`
	// RetryLastTS is when Synapse last tried and failed to reach the server,
	// in Unix milliseconds. 0 after a successful attempt.
	RetryLastTS int64 `json:"retry_last_ts"`
	// RetryInterval is how long Synapse waits after RetryLastTS before it
	// tries again, in milliseconds. 0 when the server isn't failing.
	RetryInterval int64 `json:"retry_interval"`
	// FailureTS is when the server started failing, in Unix milliseconds.
	// Nil when it isn't failing.
	FailureTS *int64 `json:"failure_ts"`
	// LastSuccessfulStreamOrdering is the stream ordering of the last event
	// sent to the server. Nil when Synapse hasn't tracked one yet.
	LastSuccessfulStreamOrdering *int64 `json:"last_successful_stream_ordering"`
}

// Failing reports whether the last attempt to reach the server failed and
// none has worked since. Synapse waits until RetryLastTS+RetryInterval before
// it tries again. ResetConnection only works when this is true.
func (d Destination) Failing() bool { return d.RetryLastTS != 0 }

// DestinationList is one page of destinations.
type DestinationList struct {
	Destinations []Destination `json:"destinations"`
	// Total counts every destination matching the filter, not just this page.
	Total     int       `json:"total"`
	NextToken PageToken `json:"next_token"`
}

// Sort orders for ListDestinationsOptions.OrderBy.
const (
	DestinationOrderName                         = "destination"
	DestinationOrderRetryLastTS                  = "retry_last_ts"
	DestinationOrderRetryInterval                = "retry_interval"
	DestinationOrderFailureTS                    = "failure_ts"
	DestinationOrderLastSuccessfulStreamOrdering = "last_successful_stream_ordering"
)

// ListDestinationsOptions filters and pages GET
// /_synapse/admin/v1/federation/destinations.
type ListDestinationsOptions struct {
	From  PageToken
	Limit int
	// OrderBy is one of the DestinationOrder constants. Synapse defaults to
	// DestinationOrderName.
	OrderBy string
	// Dir is "f" (the default) or "b" to reverse the order.
	Dir string
	// Destination matches server names that contain this text, ignoring
	// case. Synapse leaves it out of its docs and uses SQL LIKE without
	// escaping, so _ and % act as wildcards.
	Destination string
}

func (o *ListDestinationsOptions) query() url.Values {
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
	if o.Destination != "" {
		q.Set("destination", o.Destination)
	}
	return q
}

// ListDestinations returns one page of the servers this one has talked to
// over federation, failing or not.
func (s *FederationService) ListDestinations(ctx context.Context, opts *ListDestinationsOptions) (*DestinationList, error) {
	var l DestinationList
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/federation/destinations", opts.query(), nil, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// AllDestinations iterates over every destination matching opts. Paging is
// offset based, so servers added during the walk can shift pages.
func (s *FederationService) AllDestinations(ctx context.Context, opts *ListDestinationsOptions) iter.Seq2[Destination, error] {
	return func(yield func(Destination, error) bool) {
		o := ListDestinationsOptions{}
		if opts != nil {
			o = *opts
		}
		for {
			page, err := s.ListDestinations(ctx, &o)
			if err != nil {
				yield(Destination{}, err)
				return
			}
			for _, d := range page.Destinations {
				if !yield(d, nil) {
					return
				}
			}
			if page.NextToken == "" || page.NextToken == o.From || len(page.Destinations) == 0 {
				return
			}
			o.From = page.NextToken
		}
	}
}

// ErrEmptyDestination is returned for an empty server name, before any request.
var ErrEmptyDestination = errors.New("synapseadmin: destination is empty")

// GetDestination returns one remote server's connection state. It fails with
// a 404 (see IsNotFound) for a server this one has never talked to.
func (s *FederationService) GetDestination(ctx context.Context, destination string) (*Destination, error) {
	if destination == "" {
		return nil, ErrEmptyDestination
	}
	var d Destination
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/federation/destinations/"+seg(destination), nil, nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// DestinationRoom is a room shared with a destination.
type DestinationRoom struct {
	RoomID string `json:"room_id"`
	// StreamOrdering is the stream ordering of the last event sent to the
	// destination in this room.
	StreamOrdering int64 `json:"stream_ordering"`
}

// DestinationRoomList is one page of a destination's rooms.
type DestinationRoomList struct {
	Rooms []DestinationRoom `json:"rooms"`
	// Total counts every room shared with the destination.
	Total     int       `json:"total"`
	NextToken PageToken `json:"next_token"`
}

// ListDestinationRoomsOptions pages GET
// /_synapse/admin/v1/federation/destinations/<destination>/rooms.
type ListDestinationRoomsOptions struct {
	From  PageToken
	Limit int
	// Dir is "f" (the default) or "b". Rooms are ordered by room ID.
	Dir string
}

func (o *ListDestinationRoomsOptions) query() url.Values {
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
	if o.Dir != "" {
		q.Set("dir", o.Dir)
	}
	return q
}

// ListDestinationRooms returns one page of the rooms this server has sent
// events to destination in. It fails with a 404 for an unknown server.
func (s *FederationService) ListDestinationRooms(ctx context.Context, destination string, opts *ListDestinationRoomsOptions) (*DestinationRoomList, error) {
	if destination == "" {
		return nil, ErrEmptyDestination
	}
	var l DestinationRoomList
	path := "/_synapse/admin/v1/federation/destinations/" + seg(destination) + "/rooms"
	if err := s.c.Do(ctx, http.MethodGet, path, opts.query(), nil, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// AllDestinationRooms iterates over every room shared with destination.
func (s *FederationService) AllDestinationRooms(ctx context.Context, destination string, opts *ListDestinationRoomsOptions) iter.Seq2[DestinationRoom, error] {
	return func(yield func(DestinationRoom, error) bool) {
		o := ListDestinationRoomsOptions{}
		if opts != nil {
			o = *opts
		}
		for {
			page, err := s.ListDestinationRooms(ctx, destination, &o)
			if err != nil {
				yield(DestinationRoom{}, err)
				return
			}
			for _, r := range page.Rooms {
				if !yield(r, nil) {
					return
				}
			}
			if page.NextToken == "" || page.NextToken == o.From || len(page.Rooms) == 0 {
				return
			}
			o.From = page.NextToken
		}
	}
}

// ResetConnection clears the backoff for destination and wakes up the
// sender for it. Any retry happens in the background after the call
// returns. Synapse answers 400 when the server isn't failing (see
// Destination.Failing) and 404 when it doesn't know the server.
func (s *FederationService) ResetConnection(ctx context.Context, destination string) error {
	if destination == "" {
		return ErrEmptyDestination
	}
	path := "/_synapse/admin/v1/federation/destinations/" + seg(destination) + "/reset_connection"
	return s.c.Do(ctx, http.MethodPost, path, nil, struct{}{}, nil)
}
