package synapseadmin

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"net/url"
	"strconv"
)

// QuarantineChange records one piece of media being quarantined or released.
type QuarantineChange struct {
	Origin      string `json:"origin"`
	MediaID     string `json:"media_id"`
	Quarantined bool   `json:"quarantined"`
}

// UnmarshalJSON accepts quarantined as a boolean or as 0/1, which Synapse
// sends on SQLite.
func (q *QuarantineChange) UnmarshalJSON(b []byte) error {
	type plain QuarantineChange
	var v struct {
		plain
		Quarantined flexBool `json:"quarantined"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*q = QuarantineChange(v.plain)
	q.Quarantined = bool(v.Quarantined)
	return nil
}

// QuarantineChangesPage is one page of quarantine changes, oldest first.
type QuarantineChangesPage struct {
	Changes []QuarantineChange `json:"changes"`
	// NextBatch is the from value for the next page. When Changes is empty
	// it is the server's current position, so storing it lets a later call
	// return only newer changes.
	NextBatch int64 `json:"next_batch"`
}

// QuarantineChanges returns up to 100 quarantine and unquarantine records
// after position from (0 for the start). Synapse treats this feed as best
// effort: records can be missing or repeated, and only changes made through
// the quarantine admin calls are captured. Synapse 1.152+.
func (s *MediaService) QuarantineChanges(ctx context.Context, from int64) (*QuarantineChangesPage, error) {
	q := url.Values{}
	if from > 0 {
		q.Set("from", strconv.FormatInt(from, 10))
	}
	var p QuarantineChangesPage
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/media/quarantine_changes", q, nil, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// AllQuarantineChanges iterates over every change after position from until
// the server has no more. Iteration stops after the first error, which is
// yielded with a zero QuarantineChange. To resume later, page with
// QuarantineChanges and keep the last NextBatch.
func (s *MediaService) AllQuarantineChanges(ctx context.Context, from int64) iter.Seq2[QuarantineChange, error] {
	return func(yield func(QuarantineChange, error) bool) {
		for {
			p, err := s.QuarantineChanges(ctx, from)
			if err != nil {
				yield(QuarantineChange{}, err)
				return
			}
			for _, ch := range p.Changes {
				if !yield(ch, nil) {
					return
				}
			}
			if len(p.Changes) == 0 || p.NextBatch <= from {
				return
			}
			from = p.NextBatch
		}
	}
}
