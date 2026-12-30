package synapseadmin

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// LoginAs returns an access token for a local user, so an admin can act on
// their behalf. Synapse creates no device for it, so the session does not show
// in the user's device list. validUntilMS is an expiry as a Unix time in
// milliseconds; 0 means the token never expires. End the session with a
// client API logout using the token. The token also stops working when the
// admin calls logout/all.
//
// Synapse refuses to log an admin in as themselves, and the endpoint is
// disabled when Matrix Authentication Service handles login.
func (s *UsersService) LoginAs(ctx context.Context, userID string, validUntilMS int64) (string, error) {
	body := map[string]any{}
	if validUntilMS > 0 {
		body["valid_until_ms"] = validUntilMS
	}
	var r struct {
		AccessToken string `json:"access_token"`
	}
	if err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/users/"+seg(userID)+"/login", nil, body, &r); err != nil {
		return "", err
	}
	return r.AccessToken, nil
}

// SentInviteCount returns how many invites the user has sent, across all
// rooms, at or after fromTS (Unix milliseconds). Handy for spotting invite
// spam. Synapse 1.122+.
func (s *UsersService) SentInviteCount(ctx context.Context, userID string, fromTS int64) (int, error) {
	var r struct {
		InviteCount int `json:"invite_count"`
	}
	err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/users/"+seg(userID)+"/sent_invite_count",
		fromTSQuery(fromTS), nil, &r)
	return r.InviteCount, err
}

// CumulativeJoinedRoomCount returns how many rooms the user joined at or
// after fromTS (Unix milliseconds), including rooms they have since left or
// been banned from. Synapse 1.122+.
func (s *UsersService) CumulativeJoinedRoomCount(ctx context.Context, userID string, fromTS int64) (int, error) {
	var r struct {
		Count int `json:"cumulative_joined_room_count"`
	}
	err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/users/"+seg(userID)+"/cumulative_joined_room_count",
		fromTSQuery(fromTS), nil, &r)
	return r.Count, err
}

func fromTSQuery(ts int64) url.Values {
	return url.Values{"from_ts": {strconv.FormatInt(ts, 10)}}
}
