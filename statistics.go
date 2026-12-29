package synapseadmin

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"strconv"
)

// StatisticsService wraps the server statistics admin API.
type StatisticsService struct{ c *Client }

// UserMediaStats is one user's local media usage.
type UserMediaStats struct {
	UserID      string `json:"user_id"`
	DisplayName string `json:"displayname"`
	MediaCount  int64  `json:"media_count"`
	// MediaLength is the total size in bytes.
	MediaLength int64 `json:"media_length"`
}

// UserMediaStatsList is one page of UsersMedia.
type UserMediaStatsList struct {
	Users     []UserMediaStats `json:"users"`
	NextToken PageToken        `json:"next_token"`
	Total     int              `json:"total"`
}

// Orders for UserMediaStatsOptions.OrderBy.
const (
	MediaStatsOrderUserID      = "user_id"
	MediaStatsOrderDisplayName = "displayname"
	MediaStatsOrderMediaLength = "media_length"
	MediaStatsOrderMediaCount  = "media_count"
)

// UserMediaStatsOptions pages and filters UsersMedia.
type UserMediaStatsOptions struct {
	From  PageToken
	Limit int
	// OrderBy is one of the MediaStatsOrder constants. Synapse sorts by
	// user_id by default, smallest first for the size and count orders.
	OrderBy string
	// Dir is "f" (default) or "b".
	Dir string
	// FromTS and UntilTS count only media created in this range, in Unix
	// milliseconds. Zero leaves the end open.
	FromTS  int64
	UntilTS int64
	// SearchTerm matches part of the user ID localpart or display name.
	SearchTerm string
}

func (o *UserMediaStatsOptions) query() url.Values {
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
	if o.FromTS > 0 {
		q.Set("from_ts", strconv.FormatInt(o.FromTS, 10))
	}
	if o.UntilTS > 0 {
		q.Set("until_ts", strconv.FormatInt(o.UntilTS, 10))
	}
	if o.SearchTerm != "" {
		q.Set("search_term", o.SearchTerm)
	}
	return q
}

// UsersMedia returns one page of per-user local media usage.
func (s *StatisticsService) UsersMedia(ctx context.Context, opts *UserMediaStatsOptions) (*UserMediaStatsList, error) {
	var l UserMediaStatsList
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/statistics/users/media", opts.query(), nil, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// AllUsersMedia iterates over every user UsersMedia would return.
func (s *StatisticsService) AllUsersMedia(ctx context.Context, opts *UserMediaStatsOptions) iter.Seq2[UserMediaStats, error] {
	return func(yield func(UserMediaStats, error) bool) {
		o := UserMediaStatsOptions{}
		if opts != nil {
			o = *opts
		}
		for {
			page, err := s.UsersMedia(ctx, &o)
			if err != nil {
				yield(UserMediaStats{}, err)
				return
			}
			for _, u := range page.Users {
				if !yield(u, nil) {
					return
				}
			}
			if page.NextToken == "" || page.NextToken == o.From || len(page.Users) == 0 {
				return
			}
			o.From = page.NextToken
		}
	}
}

// RoomSize is a room's estimated database footprint.
type RoomSize struct {
	RoomID string `json:"room_id"`
	// EstimatedSize is in bytes, from PostgreSQL planner statistics, and
	// leaves out media.
	EstimatedSize int64 `json:"estimated_size"`
}

// LargestRooms returns the 10 rooms using the most database space, largest
// first. It only works on PostgreSQL; SQLite servers answer with a 400 error.
func (s *StatisticsService) LargestRooms(ctx context.Context) ([]RoomSize, error) {
	var r struct {
		Rooms []RoomSize `json:"rooms"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/statistics/database/rooms", nil, nil, &r); err != nil {
		return nil, err
	}
	return r.Rooms, nil
}
