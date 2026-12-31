package synapseadmin

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"net/url"
	"strconv"
)

// UsersService wraps the user admin API.
type UsersService struct{ c *Client }

// Threepid is a third-party identifier (email or msisdn) bound to a user.
type Threepid struct {
	Medium      string `json:"medium"`
	Address     string `json:"address"`
	AddedAt     int64  `json:"added_at,omitempty"`
	ValidatedAt int64  `json:"validated_at,omitempty"`
}

// ExternalID links a user to an SSO identity provider.
type ExternalID struct {
	AuthProvider string `json:"auth_provider"`
	ExternalID   string `json:"external_id"`
}

// User is a local account as returned by the admin API. Fields that Synapse
// only includes in the single-user response are empty in list results.
type User struct {
	Name         string       `json:"name"`
	DisplayName  string       `json:"displayname"`
	AvatarURL    string       `json:"avatar_url"`
	Threepids    []Threepid   `json:"threepids,omitempty"`
	ExternalIDs  []ExternalID `json:"external_ids,omitempty"`
	IsGuest      bool         `json:"is_guest"`
	Admin        bool         `json:"admin"`
	Deactivated  bool         `json:"deactivated"`
	Erased       bool         `json:"erased"`
	ShadowBanned bool         `json:"shadow_banned"`
	Locked       bool         `json:"locked"`
	Suspended    bool         `json:"suspended"`
	UserType     string       `json:"user_type"`
	AppserviceID string       `json:"appservice_id"`
	CreationTS   int64        `json:"creation_ts"`
	LastSeenTS   int64        `json:"last_seen_ts"`
}

// UserList is one page of users.
type UserList struct {
	Users     []User    `json:"users"`
	NextToken PageToken `json:"next_token"`
	Total     int       `json:"total"`
}

// ListUsersOptions filters and pages GET /_synapse/admin/v2/users (v3 with
// OnlyDeactivated).
// Nil pointers and empty strings are left out of the query.
type ListUsersOptions struct {
	From  PageToken
	Limit int
	// UserID matches user IDs containing this value.
	UserID string
	// Name matches localparts or display names containing this value.
	Name string
	// Guests set to false excludes guest users (Synapse includes them by default).
	Guests *bool
	// Admins set to true returns only admins, false excludes them.
	Admins *bool
	// Deactivated includes deactivated users when true.
	Deactivated bool
	// OnlyDeactivated returns only deactivated users. It switches the call to
	// GET /_synapse/admin/v3/users, which older Synapse releases lack, and
	// takes precedence over Deactivated.
	OnlyDeactivated bool
	// Locked includes locked users when true.
	Locked bool
	// OrderBy is a field name such as "name" or "creation_ts".
	OrderBy string
	// Dir is "f" (default) or "b".
	Dir          string
	NotUserTypes []string
}

func (o *ListUsersOptions) query() url.Values {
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
	if o.UserID != "" {
		q.Set("user_id", o.UserID)
	}
	if o.Name != "" {
		q.Set("name", o.Name)
	}
	if o.Guests != nil {
		q.Set("guests", boolStr(*o.Guests))
	}
	if o.Admins != nil {
		q.Set("admins", boolStr(*o.Admins))
	}
	if o.Deactivated || o.OnlyDeactivated {
		q.Set("deactivated", "true")
	}
	if o.Locked {
		q.Set("locked", "true")
	}
	if o.OrderBy != "" {
		q.Set("order_by", o.OrderBy)
	}
	if o.Dir != "" {
		q.Set("dir", o.Dir)
	}
	for _, t := range o.NotUserTypes {
		q.Add("not_user_type", t)
	}
	return q
}

// Get returns one user. It fails with an M_NOT_FOUND error if the user does
// not exist.
func (s *UsersService) Get(ctx context.Context, userID string) (*User, error) {
	var u User
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v2/users/"+seg(userID), nil, nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// List returns one page of users.
func (s *UsersService) List(ctx context.Context, opts *ListUsersOptions) (*UserList, error) {
	path := "/_synapse/admin/v2/users"
	if opts != nil && opts.OnlyDeactivated {
		// v3 reads deactivated=true as "only deactivated" instead of "also deactivated".
		path = "/_synapse/admin/v3/users"
	}
	var l UserList
	if err := s.c.Do(ctx, http.MethodGet, path, opts.query(), nil, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// All iterates over every user matching opts, fetching pages as needed.
// Iteration stops after the first error, which is yielded with a zero User.
//
// Synapse pages users by offset. Deactivating users inside the loop (they
// drop out of the default list) or creating them shifts later pages, so users
// get skipped or repeated. Collect the IDs first, then act on them.
func (s *UsersService) All(ctx context.Context, opts *ListUsersOptions) iter.Seq2[User, error] {
	return func(yield func(User, error) bool) {
		o := ListUsersOptions{}
		if opts != nil {
			o = *opts
		}
		for {
			page, err := s.List(ctx, &o)
			if err != nil {
				yield(User{}, err)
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

// UserUpdate is the body of PUT /_synapse/admin/v2/users/<user_id>. Only set
// fields are sent, so a zero UserUpdate changes nothing.
type UserUpdate struct {
	Password *string
	// LogoutDevices defaults to true on the server when a password is set.
	LogoutDevices *bool
	// DisplayName set to "" removes the display name.
	DisplayName *string
	// AvatarURL must be an mxc:// URI; "" removes the avatar.
	AvatarURL *string
	// Threepids replaces all of the user's third-party IDs when non-nil.
	Threepids *[]Threepid
	// ExternalIDs replaces all SSO links when non-nil.
	ExternalIDs *[]ExternalID
	Admin       *bool
	Deactivated *bool
	Locked      *bool
	// UserType sets "bot", "support" or a custom type; Null clears it.
	UserType Nullable[string]
}

// MarshalJSON sends only the fields that are set.
func (u UserUpdate) MarshalJSON() ([]byte, error) {
	m := map[string]any{}
	if u.Password != nil {
		m["password"] = *u.Password
	}
	if u.LogoutDevices != nil {
		m["logout_devices"] = *u.LogoutDevices
	}
	if u.DisplayName != nil {
		m["displayname"] = *u.DisplayName
	}
	if u.AvatarURL != nil {
		m["avatar_url"] = *u.AvatarURL
	}
	if u.Threepids != nil {
		t := *u.Threepids
		if t == nil {
			t = []Threepid{}
		}
		m["threepids"] = t
	}
	if u.ExternalIDs != nil {
		e := *u.ExternalIDs
		if e == nil {
			e = []ExternalID{}
		}
		m["external_ids"] = e
	}
	if u.Admin != nil {
		m["admin"] = *u.Admin
	}
	if u.Deactivated != nil {
		m["deactivated"] = *u.Deactivated
	}
	if u.Locked != nil {
		m["locked"] = *u.Locked
	}
	u.UserType.put(m, "user_type")
	return json.Marshal(m)
}

// Put creates the user if it does not exist, or modifies it. created is true
// when Synapse answered 201 Created.
func (s *UsersService) Put(ctx context.Context, userID string, update UserUpdate) (user *User, created bool, err error) {
	var u User
	status, err := s.c.do(ctx, http.MethodPut, "/_synapse/admin/v2/users/"+seg(userID), nil, update, &u)
	if err != nil {
		return nil, false, err
	}
	return &u, status == http.StatusCreated, nil
}

// Deactivate deactivates an account. With erase set, Synapse also marks the
// user as GDPR-erased.
func (s *UsersService) Deactivate(ctx context.Context, userID string, erase bool) error {
	return s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/deactivate/"+seg(userID), nil,
		map[string]any{"erase": erase}, nil)
}

// ResetPassword sets a new password. Devices are logged out unless
// logoutDevices is false.
func (s *UsersService) ResetPassword(ctx context.Context, userID, newPassword string, logoutDevices bool) error {
	return s.c.Do(ctx, http.MethodPost, "/_synapse/admin/v1/reset_password/"+seg(userID), nil,
		map[string]any{"new_password": newPassword, "logout_devices": logoutDevices}, nil)
}

// IsAdmin reports whether the user is a server admin.
func (s *UsersService) IsAdmin(ctx context.Context, userID string) (bool, error) {
	var r struct {
		Admin bool `json:"admin"`
	}
	err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/users/"+seg(userID)+"/admin", nil, nil, &r)
	return r.Admin, err
}

// SetAdmin grants or removes server admin.
func (s *UsersService) SetAdmin(ctx context.Context, userID string, admin bool) error {
	return s.c.Do(ctx, http.MethodPut, "/_synapse/admin/v1/users/"+seg(userID)+"/admin", nil,
		map[string]any{"admin": admin}, nil)
}

// SetShadowBan shadow-bans (true) or un-shadow-bans (false) a user.
func (s *UsersService) SetShadowBan(ctx context.Context, userID string, banned bool) error {
	method := http.MethodPost
	if !banned {
		method = http.MethodDelete
	}
	return s.c.Do(ctx, method, "/_synapse/admin/v1/users/"+seg(userID)+"/shadow_ban", nil, nil, nil)
}

// JoinedRooms returns the IDs of rooms the user is joined to.
func (s *UsersService) JoinedRooms(ctx context.Context, userID string) ([]string, error) {
	var r struct {
		JoinedRooms []string `json:"joined_rooms"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/users/"+seg(userID)+"/joined_rooms", nil, nil, &r); err != nil {
		return nil, err
	}
	return r.JoinedRooms, nil
}

// Device is one of a user's devices.
type Device struct {
	DeviceID          string `json:"device_id"`
	DisplayName       string `json:"display_name"`
	LastSeenIP        string `json:"last_seen_ip"`
	LastSeenTS        int64  `json:"last_seen_ts"`
	LastSeenUserAgent string `json:"last_seen_user_agent"`
	UserID            string `json:"user_id"`
}

// Devices lists a user's devices.
func (s *UsersService) Devices(ctx context.Context, userID string) ([]Device, error) {
	var r struct {
		Devices []Device `json:"devices"`
	}
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v2/users/"+seg(userID)+"/devices", nil, nil, &r); err != nil {
		return nil, err
	}
	return r.Devices, nil
}

// DeleteDevice deletes one device and its access tokens.
func (s *UsersService) DeleteDevice(ctx context.Context, userID, deviceID string) error {
	return s.c.Do(ctx, http.MethodDelete, "/_synapse/admin/v2/users/"+seg(userID)+"/devices/"+seg(deviceID), nil, nil, nil)
}

// Connection is one client connection reported by whois.
type Connection struct {
	IP        string `json:"ip"`
	LastSeen  int64  `json:"last_seen"`
	UserAgent string `json:"user_agent"`
}

// Whois describes a user's active sessions, keyed by device ID.
type Whois struct {
	UserID  string                 `json:"user_id"`
	Devices map[string]WhoisDevice `json:"devices"`
}

// WhoisDevice lists the sessions seen for one device.
type WhoisDevice struct {
	Sessions []WhoisSession `json:"sessions"`
}

// WhoisSession lists the connections in one session.
type WhoisSession struct {
	Connections []Connection `json:"connections"`
}

// Whois returns session information for a user.
func (s *UsersService) Whois(ctx context.Context, userID string) (*Whois, error) {
	var w Whois
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/whois/"+seg(userID), nil, nil, &w); err != nil {
		return nil, err
	}
	return &w, nil
}

// UsernameAvailable checks whether a localpart can be registered. A taken
// name returns false with a nil error; an invalid one returns the server error.
func (s *UsersService) UsernameAvailable(ctx context.Context, localpart string) (bool, error) {
	var r struct {
		Available bool `json:"available"`
	}
	err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/username_available", url.Values{"username": {localpart}}, nil, &r)
	if HasErrCode(err, ErrCodeUserInUse) {
		return false, nil
	}
	return r.Available, err
}

// UserMedia is a piece of local media uploaded by a user.
type UserMedia struct {
	MediaID            string `json:"media_id"`
	MediaType          string `json:"media_type"`
	MediaLength        int64  `json:"media_length"`
	UploadName         string `json:"upload_name"`
	CreatedTS          int64  `json:"created_ts"`
	LastAccessTS       int64  `json:"last_access_ts"`
	QuarantinedBy      string `json:"quarantined_by"`
	SafeFromQuarantine bool   `json:"safe_from_quarantine"`
}

// UnmarshalJSON accepts flags sent as booleans or as 0/1.
func (m *UserMedia) UnmarshalJSON(b []byte) error {
	type plain UserMedia
	var v struct {
		plain
		SafeFromQuarantine flexBool `json:"safe_from_quarantine"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*m = UserMedia(v.plain)
	m.SafeFromQuarantine = bool(v.SafeFromQuarantine)
	return nil
}

// UserMediaList is one page of a user's media.
type UserMediaList struct {
	Media     []UserMedia `json:"media"`
	NextToken PageToken   `json:"next_token"`
	Total     int         `json:"total"`
}

// ListUserMediaOptions pages GET /_synapse/admin/v1/users/<user_id>/media.
type ListUserMediaOptions struct {
	From  PageToken
	Limit int
	// OrderBy is a field such as "created_ts" or "media_length". With neither
	// OrderBy nor Dir set, Synapse returns newest first.
	OrderBy string
	// Dir is "f" (oldest first) or "b".
	Dir string
}

func (o *ListUserMediaOptions) query() url.Values {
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
	return q
}

// Media returns one page of media uploaded by a local user.
func (s *UsersService) Media(ctx context.Context, userID string, opts *ListUserMediaOptions) (*UserMediaList, error) {
	var l UserMediaList
	if err := s.c.Do(ctx, http.MethodGet, "/_synapse/admin/v1/users/"+seg(userID)+"/media", opts.query(), nil, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// AllMedia iterates over every piece of media a local user uploaded.
//
// Synapse pages media by offset, so deleting media inside the loop shifts
// later pages and skips items. Collect the media IDs first and delete after
// the loop, or call DeleteMedia until it deletes nothing.
func (s *UsersService) AllMedia(ctx context.Context, userID string, opts *ListUserMediaOptions) iter.Seq2[UserMedia, error] {
	return func(yield func(UserMedia, error) bool) {
		o := ListUserMediaOptions{}
		if opts != nil {
			o = *opts
		}
		for {
			page, err := s.Media(ctx, userID, &o)
			if err != nil {
				yield(UserMedia{}, err)
				return
			}
			for _, m := range page.Media {
				if !yield(m, nil) {
					return
				}
			}
			if page.NextToken == "" || page.NextToken == o.From || len(page.Media) == 0 {
				return
			}
			o.From = page.NextToken
		}
	}
}

// DeleteMedia deletes up to limit (0 for the server default) of a user's
// local media, in the order given by opts, and returns the deleted media IDs.
func (s *UsersService) DeleteMedia(ctx context.Context, userID string, opts *ListUserMediaOptions) (*DeletedMedia, error) {
	var d DeletedMedia
	if err := s.c.Do(ctx, http.MethodDelete, "/_synapse/admin/v1/users/"+seg(userID)+"/media", opts.query(), nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}
