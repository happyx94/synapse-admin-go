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

// EventReportsService wraps the event report admin API: reports that users
// file against single events with POST /_matrix/client/v3/rooms/<room>/report/<event>.
type EventReportsService struct{ c *Client }

// EventReport is one entry of GET /_synapse/admin/v1/event_reports.
type EventReport struct {
	ID int64 `json:"id"`
	// ReceivedTS is when the report arrived, in Unix milliseconds.
	ReceivedTS int64  `json:"received_ts"`
	RoomID     string `json:"room_id"`
	// Name and CanonicalAlias describe the room; both are empty when unset.
	Name           string `json:"name"`
	CanonicalAlias string `json:"canonical_alias"`
	EventID        string `json:"event_id"`
	// UserID is the user who filed the report.
	UserID string `json:"user_id"`
	// Sender sent the reported event. It is empty when the server no longer
	// has the event.
	Sender string `json:"sender"`
	// Reason is the reporter's comment, often empty.
	Reason string `json:"-"`
	// Score is -100 (most offensive) to 0 (inoffensive) by the spec, though
	// servers don't enforce the range. Nil when the reporter didn't give one.
	Score *int `json:"-"`
}

// UnmarshalJSON decodes a report. reason and score come straight from what
// the client sent, and older servers didn't check their types, so a value of
// the wrong type is dropped instead of failing the whole page.
func (r *EventReport) UnmarshalJSON(b []byte) error {
	type plain EventReport
	var aux struct {
		plain
		Reason json.RawMessage `json:"reason"`
		Score  json.RawMessage `json:"score"`
	}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	*r = EventReport(aux.plain)
	r.Reason, r.Score = "", nil
	var s string
	if json.Unmarshal(aux.Reason, &s) == nil {
		r.Reason = s
	}
	var n int
	if json.Unmarshal(aux.Score, &n) == nil && string(aux.Score) != "null" {
		r.Score = &n
	}
	return nil
}

// MarshalJSON writes the report with Synapse's field names. Fields Synapse
// sends as null come back as "".
func (r EventReport) MarshalJSON() ([]byte, error) {
	type plain EventReport
	return json.Marshal(struct {
		plain
		Reason string `json:"reason"`
		Score  *int   `json:"score"`
	}{plain(r), r.Reason, r.Score})
}

// EventReportDetails adds the reported event, as GET
// /_synapse/admin/v1/event_reports/<id> returns it.
type EventReportDetails struct {
	EventReport
	// Event is the reported event's JSON as the server stored it.
	Event json.RawMessage `json:"event_json"`
}

// UnmarshalJSON decodes the report and the event. EventReport's own
// UnmarshalJSON would otherwise swallow the event_json field.
func (d *EventReportDetails) UnmarshalJSON(b []byte) error {
	var ev struct {
		Event json.RawMessage `json:"event_json"`
	}
	if err := json.Unmarshal(b, &ev); err != nil {
		return err
	}
	if err := d.EventReport.UnmarshalJSON(b); err != nil {
		return err
	}
	d.Event = ev.Event
	return nil
}

// MarshalJSON writes the report and the event with Synapse's field names.
func (d EventReportDetails) MarshalJSON() ([]byte, error) {
	type plain EventReport
	var ev json.RawMessage
	if len(d.Event) > 0 {
		ev = d.Event
	}
	return json.Marshal(struct {
		plain
		Reason string          `json:"reason"`
		Score  *int            `json:"score"`
		Event  json.RawMessage `json:"event_json,omitempty"`
	}{plain(d.EventReport), d.Reason, d.Score, ev})
}

// EventReportList is one page of event reports.
type EventReportList struct {
	Reports []EventReport `json:"event_reports"`
	// Total counts every report matching the filters, not just this page.
	Total     int       `json:"total"`
	NextToken PageToken `json:"next_token"`
}

// ListEventReportsOptions filters and pages GET /_synapse/admin/v1/event_reports.
type ListEventReportsOptions struct {
	From  PageToken
	Limit int
	// Dir is "b" (newest first, the default) or "f".
	Dir string
	// UserID matches reporters whose user ID contains this text. Synapse
	// uses SQL LIKE without escaping, so _ and % act as wildcards.
	UserID string
	// RoomID matches room IDs that contain this text (LIKE, as UserID).
	RoomID string
	// EventSender is the exact user ID of whoever sent the reported events.
	EventSender string
}

func (o *ListEventReportsOptions) query() url.Values {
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
	if o.UserID != "" {
		q.Set("user_id", o.UserID)
	}
	if o.RoomID != "" {
		q.Set("room_id", o.RoomID)
	}
	if o.EventSender != "" {
		q.Set("event_sender_user_id", o.EventSender)
	}
	return q
}

// List returns one page of event reports.
func (s *EventReportsService) List(ctx context.Context, opts *ListEventReportsOptions) (*EventReportList, error) {
	var l EventReportList
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/event_reports", opts.query(), nil, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// All iterates over every event report matching opts. Synapse pages by
// offset, so reports filed or deleted during the walk can shift pages and
// repeat or skip entries. Collect IDs first if you plan to delete them.
func (s *EventReportsService) All(ctx context.Context, opts *ListEventReportsOptions) iter.Seq2[EventReport, error] {
	return func(yield func(EventReport, error) bool) {
		o := ListEventReportsOptions{}
		if opts != nil {
			o = *opts
		}
		for {
			page, err := s.List(ctx, &o)
			if err != nil {
				yield(EventReport{}, err)
				return
			}
			for _, r := range page.Reports {
				if !yield(r, nil) {
					return
				}
			}
			if page.NextToken == "" || page.NextToken == o.From || len(page.Reports) == 0 {
				return
			}
			o.From = page.NextToken
		}
	}
}

var errReportID = errors.New("synapseadmin: report ID must not be negative")

// Get returns one event report with the reported event. Synapse answers
// 404 when it no longer has the event or the room's stats, even though List
// still shows the report; Delete works either way.
func (s *EventReportsService) Get(ctx context.Context, id int64) (*EventReportDetails, error) {
	if id < 0 {
		return nil, errReportID
	}
	var d EventReportDetails
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/event_reports/"+strconv.FormatInt(id, 10), nil, nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// Delete removes an event report. The reported event stays.
func (s *EventReportsService) Delete(ctx context.Context, id int64) error {
	if id < 0 {
		return errReportID
	}
	return s.c.Do(ctx, http.MethodDelete, "/_synapse/admin/v1/event_reports/"+strconv.FormatInt(id, 10), nil, nil, nil)
}

// UserReportsService wraps the user report admin API (Synapse 1.152+):
// reports filed against a user with POST /_matrix/client/v3/users/<user>/report.
type UserReportsService struct{ c *Client }

// UserReport is a report filed against a local user. Synapse drops reports
// about remote or unknown users without storing them.
type UserReport struct {
	ID int64 `json:"id"`
	// ReceivedTS is when the report arrived, in Unix milliseconds.
	ReceivedTS int64 `json:"received_ts"`
	// TargetUserID is the user being reported.
	TargetUserID string `json:"target_user_id"`
	// UserID is the user who filed the report.
	UserID string `json:"user_id"`
	Reason string `json:"reason"`
}

// UserReportList is one page of user reports.
type UserReportList struct {
	Reports []UserReport `json:"user_reports"`
	// Total counts every report matching the filters, not just this page.
	Total     int       `json:"total"`
	NextToken PageToken `json:"next_token"`
}

// ListUserReportsOptions filters and pages GET /_synapse/admin/v1/user_reports.
type ListUserReportsOptions struct {
	From  PageToken
	Limit int
	// Dir is "b" (newest first, the default) or "f".
	Dir string
	// UserID matches reporters whose user ID contains this text. Synapse
	// uses SQL LIKE without escaping, so _ and % act as wildcards.
	UserID string
	// TargetUserID matches reported users whose user ID contains this text
	// (LIKE, as UserID).
	TargetUserID string
}

func (o *ListUserReportsOptions) query() url.Values {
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
	if o.UserID != "" {
		q.Set("user_id", o.UserID)
	}
	if o.TargetUserID != "" {
		q.Set("target_user_id", o.TargetUserID)
	}
	return q
}

// List returns one page of user reports.
func (s *UserReportsService) List(ctx context.Context, opts *ListUserReportsOptions) (*UserReportList, error) {
	var l UserReportList
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/user_reports", opts.query(), nil, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// All iterates over every user report matching opts. Paging is offset
// based, with the same caveat as EventReportsService.All.
func (s *UserReportsService) All(ctx context.Context, opts *ListUserReportsOptions) iter.Seq2[UserReport, error] {
	return func(yield func(UserReport, error) bool) {
		o := ListUserReportsOptions{}
		if opts != nil {
			o = *opts
		}
		for {
			page, err := s.List(ctx, &o)
			if err != nil {
				yield(UserReport{}, err)
				return
			}
			for _, r := range page.Reports {
				if !yield(r, nil) {
					return
				}
			}
			if page.NextToken == "" || page.NextToken == o.From || len(page.Reports) == 0 {
				return
			}
			o.From = page.NextToken
		}
	}
}

// Get returns one user report.
func (s *UserReportsService) Get(ctx context.Context, id int64) (*UserReport, error) {
	if id < 0 {
		return nil, errReportID
	}
	var r UserReport
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/user_reports/"+strconv.FormatInt(id, 10), nil, nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Delete removes a user report.
func (s *UserReportsService) Delete(ctx context.Context, id int64) error {
	if id < 0 {
		return errReportID
	}
	return s.c.Do(ctx, http.MethodDelete, "/_synapse/admin/v1/user_reports/"+strconv.FormatInt(id, 10), nil, nil, nil)
}
