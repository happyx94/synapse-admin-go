package synapseadmin

import (
	"context"
	"encoding/json"
	"net/http"
)

// Pusher is a push notification target registered by one of a user's
// clients.
type Pusher struct {
	AppDisplayName    string `json:"app_display_name"`
	AppID             string `json:"app_id"`
	DeviceDisplayName string `json:"device_display_name"`
	// Kind is "http" or "email".
	Kind       string     `json:"kind"`
	Lang       string     `json:"lang"`
	ProfileTag string     `json:"profile_tag"`
	Pushkey    string     `json:"pushkey"`
	Enabled    bool       `json:"enabled"`
	DeviceID   string     `json:"device_id"`
	Data       PusherData `json:"data"`
}

// PusherData is the pusher's implementation data. Extra holds every key,
// including URL and Format.
type PusherData struct {
	// URL is the push gateway for http pushers.
	URL string `json:"url"`
	// Format is the notification format, such as "event_id_only".
	Format string         `json:"format"`
	Extra  map[string]any `json:"-"`
}

// UnmarshalJSON fills the known fields and keeps every key in Extra.
func (d *PusherData) UnmarshalJSON(b []byte) error {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*d = PusherData{Extra: m}
	d.URL, _ = m["url"].(string)
	d.Format, _ = m["format"].(string)
	return nil
}

// MarshalJSON writes Extra with URL and Format on top. An empty URL or
// Format leaves the field out, even if Extra has it.
func (d PusherData) MarshalJSON() ([]byte, error) {
	m := make(map[string]any, len(d.Extra)+2)
	for k, v := range d.Extra {
		m[k] = v
	}
	delete(m, "url")
	delete(m, "format")
	if d.URL != "" {
		m["url"] = d.URL
	}
	if d.Format != "" {
		m["format"] = d.Format
	}
	return json.Marshal(m)
}

// Pushers lists a local user's pushers.
func (s *UsersService) Pushers(ctx context.Context, userID string) ([]Pusher, error) {
	var r struct {
		Pushers []Pusher `json:"pushers"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/users/"+seg(userID)+"/pushers", nil, nil, &r); err != nil {
		return nil, err
	}
	return r.Pushers, nil
}

// AccountData is a user's account data, keyed by event type. Values are
// left as raw JSON.
type AccountData struct {
	Global map[string]json.RawMessage `json:"global"`
	// Rooms maps room ID to that room's account data.
	Rooms map[string]map[string]json.RawMessage `json:"rooms"`
}

// AccountData returns a local user's global and per-room account data.
func (s *UsersService) AccountData(ctx context.Context, userID string) (*AccountData, error) {
	var r struct {
		AccountData AccountData `json:"account_data"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/users/"+seg(userID)+"/accountdata", nil, nil, &r); err != nil {
		return nil, err
	}
	return &r.AccountData, nil
}

// Memberships maps room ID to the user's membership ("join", "leave",
// "invite", "ban" or "knock") in every room the server knows the user in,
// including rooms the user left. It also works for remote users, as far as
// this server has seen them; remote memberships can be stale once no local
// user is in the room.
func (s *UsersService) Memberships(ctx context.Context, userID string) (map[string]string, error) {
	var r struct {
		Memberships map[string]string `json:"memberships"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/users/"+seg(userID)+"/memberships", nil, nil, &r); err != nil {
		return nil, err
	}
	return r.Memberships, nil
}

// Device returns one of a user's devices. It fails with M_NOT_FOUND if the
// device does not exist.
func (s *UsersService) Device(ctx context.Context, userID, deviceID string) (*Device, error) {
	var d Device
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v2/users/"+seg(userID)+"/devices/"+seg(deviceID), nil, nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// SetDeviceDisplayName renames one of a user's devices.
func (s *UsersService) SetDeviceDisplayName(ctx context.Context, userID, deviceID, name string) error {
	return s.c.Do(ctx, http.MethodPut, "/_synapse/admin/v2/users/"+seg(userID)+"/devices/"+seg(deviceID), nil,
		map[string]any{"display_name": name}, nil)
}

// CreateDevice creates a device with the given ID for a local user. It does
// nothing if the device already exists. The device has no access token;
// use it, for example, to give a bridge or bot a fixed device ID.
func (s *UsersService) CreateDevice(ctx context.Context, userID, deviceID string) error {
	return s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v2/users/"+seg(userID)+"/devices", nil,
		map[string]any{"device_id": deviceID}, nil)
}

// DeleteDevices deletes several of a user's devices and their access tokens
// in one call. Unknown device IDs are ignored.
func (s *UsersService) DeleteDevices(ctx context.Context, userID string, deviceIDs []string) error {
	if deviceIDs == nil {
		deviceIDs = []string{}
	}
	return s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v2/users/"+seg(userID)+"/delete_devices", nil,
		map[string]any{"devices": deviceIDs}, nil)
}
