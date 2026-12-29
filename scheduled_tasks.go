package synapseadmin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// ScheduledTasksService wraps the scheduled tasks admin API (Synapse 1.130+).
type ScheduledTasksService struct{ c *Client }

// Scheduled task states.
const (
	TaskStatusScheduled = "scheduled"
	TaskStatusActive    = "active"
	TaskStatusComplete  = "complete"
	TaskStatusCancelled = "cancelled"
	TaskStatusFailed    = "failed"
)

// ScheduledTask is one background task, such as a room shutdown or a user
// redaction.
type ScheduledTask struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Status string `json:"status"`
	// TimestampMS is when a scheduled task will start, otherwise when its
	// state last changed, in Unix milliseconds.
	TimestampMS int64  `json:"timestamp_ms"`
	ResourceID  string `json:"resource_id"`
	// Result is whatever the task returned; null or empty when there is none.
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
}

// ScheduledTasksOptions filters List. Empty fields don't filter.
type ScheduledTasksOptions struct {
	// Actions keeps tasks with any of these action names, such as
	// "shutdown_room" or "redact_all_events". More than one needs Synapse
	// 1.160+; older servers use only the first.
	Actions    []string
	ResourceID string
	// Statuses keeps tasks in any of these states (TaskStatus constants).
	// More than one needs Synapse 1.160+; older servers use only the first.
	Statuses []string
	// MaxTimestampMS keeps tasks with a timestamp before this, in Unix
	// milliseconds.
	MaxTimestampMS int64
}

func (o *ScheduledTasksOptions) query() url.Values {
	q := url.Values{}
	if o == nil {
		return q
	}
	for _, a := range o.Actions {
		q.Add("action_name", a)
	}
	if o.ResourceID != "" {
		q.Set("resource_id", o.ResourceID)
	}
	// The docs say "status", but Synapse 1.130 only reads "job_status" and
	// later versions read both, so job_status filters on every version.
	for _, s := range o.Statuses {
		q.Add("job_status", s)
	}
	if o.MaxTimestampMS > 0 {
		q.Set("max_timestamp", strconv.FormatInt(o.MaxTimestampMS, 10))
	}
	return q
}

// List returns the scheduled tasks Synapse still keeps. Finished tasks are
// cleaned up after a while, so this is not a full history.
func (s *ScheduledTasksService) List(ctx context.Context, opts *ScheduledTasksOptions) ([]ScheduledTask, error) {
	var r struct {
		Tasks []ScheduledTask `json:"scheduled_tasks"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/scheduled_tasks", opts.query(), nil, &r); err != nil {
		return nil, err
	}
	return r.Tasks, nil
}
