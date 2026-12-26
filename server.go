package synapseadmin

import (
	"context"
	"net/http"
)

// ServerService wraps server-wide admin endpoints.
type ServerService struct{ c *Client }

// Version returns the Synapse version string, for example "1.120.0".
func (s *ServerService) Version(ctx context.Context) (string, error) {
	var r struct {
		ServerVersion string `json:"server_version"`
	}
	err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/server_version", nil, nil, &r)
	return r.ServerVersion, err
}

// SendNotice sends a plain text server notice to a local user and returns the
// event ID. The server must have server notices configured.
func (s *ServerService) SendNotice(ctx context.Context, userID, body string) (string, error) {
	return s.SendNoticeContent(ctx, userID, map[string]any{"msgtype": "m.text", "body": body})
}

// SendNoticeContent sends a server notice with custom event content.
func (s *ServerService) SendNoticeContent(ctx context.Context, userID string, content map[string]any) (string, error) {
	var r struct {
		EventID string `json:"event_id"`
	}
	err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/send_server_notice", nil,
		map[string]any{"user_id": userID, "content": content}, &r)
	return r.EventID, err
}

// BackgroundUpdatesService wraps the background updates admin API.
type BackgroundUpdatesService struct{ c *Client }

// BackgroundUpdate is the update currently running on one database.
type BackgroundUpdate struct {
	Name              string  `json:"name"`
	TotalItemCount    int64   `json:"total_item_count"`
	TotalDurationMs   float64 `json:"total_duration_ms"`
	AverageItemsPerMs float64 `json:"average_items_per_ms"`
}

// BackgroundUpdatesStatus is keyed by database name (usually "master").
type BackgroundUpdatesStatus struct {
	Enabled        bool                        `json:"enabled"`
	CurrentUpdates map[string]BackgroundUpdate `json:"current_updates"`
}

// Status returns whether updates are enabled and what is running.
func (s *BackgroundUpdatesService) Status(ctx context.Context) (*BackgroundUpdatesStatus, error) {
	var st BackgroundUpdatesStatus
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/background_updates/status", nil, nil, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// Enabled reports whether background updates are running.
func (s *BackgroundUpdatesService) Enabled(ctx context.Context) (bool, error) {
	var r struct {
		Enabled bool `json:"enabled"`
	}
	err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/background_updates/enabled", nil, nil, &r)
	return r.Enabled, err
}

// SetEnabled pauses or resumes background updates until the next restart and
// returns the new state.
func (s *BackgroundUpdatesService) SetEnabled(ctx context.Context, enabled bool) (bool, error) {
	var r struct {
		Enabled bool `json:"enabled"`
	}
	err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/background_updates/enabled", nil,
		map[string]any{"enabled": enabled}, &r)
	return r.Enabled, err
}

// Background jobs that StartJob accepts.
const (
	JobPopulateStatsProcessRooms = "populate_stats_process_rooms"
	JobRegenerateDirectory       = "regenerate_directory"
)

// StartJob schedules a background job such as JobRegenerateDirectory.
func (s *BackgroundUpdatesService) StartJob(ctx context.Context, jobName string) error {
	return s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/background_updates/start_job", nil,
		map[string]any{"job_name": jobName}, nil)
}
