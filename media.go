package synapseadmin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// MediaService wraps the media admin API.
type MediaService struct{ c *Client }

// MediaInfo describes one piece of local or cached remote media.
type MediaInfo struct {
	MediaOrigin        string `json:"media_origin"`
	UserID             string `json:"user_id"`
	MediaID            string `json:"media_id"`
	MediaType          string `json:"media_type"`
	MediaLength        int64  `json:"media_length"`
	UploadName         string `json:"upload_name"`
	CreatedTS          int64  `json:"created_ts"`
	FilesystemID       string `json:"filesystem_id"`
	LastAccessTS       int64  `json:"last_access_ts"`
	QuarantinedBy      string `json:"quarantined_by"`
	Authenticated      bool   `json:"authenticated"`
	SafeFromQuarantine bool   `json:"safe_from_quarantine"`
	SHA256             string `json:"sha256"`
}

// UnmarshalJSON accepts flags sent as booleans or as 0/1.
func (m *MediaInfo) UnmarshalJSON(b []byte) error {
	type plain MediaInfo
	var v struct {
		plain
		Authenticated      flexBool `json:"authenticated"`
		SafeFromQuarantine flexBool `json:"safe_from_quarantine"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*m = MediaInfo(v.plain)
	m.Authenticated = bool(v.Authenticated)
	m.SafeFromQuarantine = bool(v.SafeFromQuarantine)
	return nil
}

// DeletedMedia lists media IDs removed by a delete call.
type DeletedMedia struct {
	DeletedMedia []string `json:"deleted_media"`
	Total        int      `json:"total"`
}

// RoomMedia lists the mxc:// URIs of media seen in a room's unencrypted events.
type RoomMedia struct {
	Local  []string `json:"local"`
	Remote []string `json:"remote"`
}

// ParseMXC splits an mxc://server/media_id URI.
func ParseMXC(uri string) (serverName, mediaID string, err error) {
	rest, ok := strings.CutPrefix(uri, "mxc://")
	if !ok {
		return "", "", fmt.Errorf("synapseadmin: not an mxc URI: %q", uri)
	}
	serverName, mediaID, ok = strings.Cut(rest, "/")
	if !ok || serverName == "" || mediaID == "" || strings.Contains(mediaID, "/") {
		return "", "", fmt.Errorf("synapseadmin: malformed mxc URI: %q", uri)
	}
	return serverName, mediaID, nil
}

// Info returns details for one piece of media. Uncached remote media gives a
// 404.
func (s *MediaService) Info(ctx context.Context, serverName, mediaID string) (*MediaInfo, error) {
	var r struct {
		MediaInfo MediaInfo `json:"media_info"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/media/"+seg(serverName)+"/"+seg(mediaID), nil, nil, &r); err != nil {
		return nil, err
	}
	return &r.MediaInfo, nil
}

// InRoom lists media referenced from a room's unencrypted events.
func (s *MediaService) InRoom(ctx context.Context, roomID string) (*RoomMedia, error) {
	var r RoomMedia
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/room/"+seg(roomID)+"/media", nil, nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Quarantine marks one piece of local or remote media as inaccessible.
func (s *MediaService) Quarantine(ctx context.Context, serverName, mediaID string) error {
	return s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/media/quarantine/"+seg(serverName)+"/"+seg(mediaID), nil, struct{}{}, nil)
}

// Unquarantine reverses Quarantine.
func (s *MediaService) Unquarantine(ctx context.Context, serverName, mediaID string) error {
	return s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/media/unquarantine/"+seg(serverName)+"/"+seg(mediaID), nil, struct{}{}, nil)
}

// QuarantineRoom quarantines all local and remote media in a room and returns
// how many items were quarantined.
func (s *MediaService) QuarantineRoom(ctx context.Context, roomID string) (int, error) {
	var r struct {
		NumQuarantined int `json:"num_quarantined"`
	}
	err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/room/"+seg(roomID)+"/media/quarantine", nil, struct{}{}, &r)
	return r.NumQuarantined, err
}

// QuarantineUser quarantines all local media a local user uploaded.
func (s *MediaService) QuarantineUser(ctx context.Context, userID string) (int, error) {
	var r struct {
		NumQuarantined int `json:"num_quarantined"`
	}
	err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/user/"+seg(userID)+"/media/quarantine", nil, struct{}{}, &r)
	return r.NumQuarantined, err
}

// Protect stops a piece of local media from being quarantined.
func (s *MediaService) Protect(ctx context.Context, mediaID string) error {
	return s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/media/protect/"+seg(mediaID), nil, struct{}{}, nil)
}

// Unprotect reverses Protect.
func (s *MediaService) Unprotect(ctx context.Context, mediaID string) error {
	return s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/media/unprotect/"+seg(mediaID), nil, struct{}{}, nil)
}

// Delete removes one piece of local media (and its thumbnails) from disk.
func (s *MediaService) Delete(ctx context.Context, serverName, mediaID string) (*DeletedMedia, error) {
	var d DeletedMedia
	if err := s.c.Do(ctx, http.MethodDelete, "/_synapse/admin/v1/media/"+seg(serverName)+"/"+seg(mediaID), nil, nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// DeleteBeforeOptions selects local media for DeleteBefore.
type DeleteBeforeOptions struct {
	// BeforeTS is a Unix timestamp in milliseconds; media last accessed before
	// it is deleted. Required.
	BeforeTS int64
	// SizeGT only deletes files larger than this many bytes.
	SizeGT int64
	// KeepProfiles set to false also deletes media used in avatars. The server
	// default is true.
	KeepProfiles *bool
}

// DeleteBefore deletes local media last accessed before opts.BeforeTS.
func (s *MediaService) DeleteBefore(ctx context.Context, opts DeleteBeforeOptions) (*DeletedMedia, error) {
	if opts.BeforeTS <= 0 {
		return nil, fmt.Errorf("synapseadmin: DeleteBefore needs BeforeTS")
	}
	q := url.Values{"before_ts": {strconv.FormatInt(opts.BeforeTS, 10)}}
	if opts.SizeGT > 0 {
		q.Set("size_gt", strconv.FormatInt(opts.SizeGT, 10))
	}
	if opts.KeepProfiles != nil {
		q.Set("keep_profiles", boolStr(*opts.KeepProfiles))
	}
	var d DeletedMedia
	if err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/media/delete", q, struct{}{}, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// PurgeRemoteCache removes cached remote media last accessed before beforeTS
// (Unix milliseconds) and returns how many items were deleted.
func (s *MediaService) PurgeRemoteCache(ctx context.Context, beforeTS int64) (int, error) {
	if beforeTS <= 0 {
		return 0, fmt.Errorf("synapseadmin: PurgeRemoteCache needs beforeTS")
	}
	var r struct {
		Deleted int `json:"deleted"`
	}
	q := url.Values{"before_ts": {strconv.FormatInt(beforeTS, 10)}}
	err := s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/purge_media_cache", q, struct{}{}, &r)
	return r.Deleted, err
}
