package synapseadmin

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestRegistrationMAC(t *testing.T) {
	// Expected values computed with Python's hmac module, following the
	// algorithm in the Synapse docs.
	if got := RegistrationMAC("s3cret", "abc", SharedSecretRegistration{Username: "pepper_roni", Password: "pizza", Admin: true}); got != "661a58a264624690bd365d3b848e5790d88c8aaf" {
		t.Errorf("admin mac = %s", got)
	}
	if got := RegistrationMAC("s3cret", "abc", SharedSecretRegistration{Username: "bot1", Password: "pw", UserType: "bot"}); got != "3434baa5f202b3ca856387c3dae7d29d38d8812c" {
		t.Errorf("user type mac = %s", got)
	}
}

func TestRegisterWithSharedSecret(t *testing.T) {
	ft := &fakeTransport{t: t, resps: []fakeResp{
		{body: `{"nonce":"abc"}`},
		{body: `{"user_id":"@pepper_roni:example.org","home_server":"example.org","access_token":"tok","device_id":"D1"}`},
	}}
	u, err := RegisterWithSharedSecret(context.Background(), "https://matrix.example.org", "s3cret",
		SharedSecretRegistration{Username: "pepper_roni", Password: "pizza", Admin: true, DisplayName: "Pepper", DeviceID: "D1"},
		WithHTTPClient(&http.Client{Transport: ft}))
	if err != nil {
		t.Fatal(err)
	}
	if u.UserID != "@pepper_roni:example.org" || u.AccessToken != "tok" || u.DeviceID != "D1" || u.HomeServer != "example.org" {
		t.Errorf("user = %+v", u)
	}
	if r := ft.reqs[0]; r.method != "GET" || r.uri != "/_synapse/admin/v1/register" || r.header.Get("Authorization") != "" {
		t.Errorf("nonce req = %s %s auth=%q", r.method, r.uri, r.header.Get("Authorization"))
	}
	r := ft.reqs[1]
	if r.method != "POST" || r.header.Get("Authorization") != "" {
		t.Errorf("register req = %s auth=%q", r.method, r.header.Get("Authorization"))
	}
	m := bodyMap(t, r.body)
	if m["nonce"] != "abc" || m["username"] != "pepper_roni" || m["password"] != "pizza" || m["admin"] != true ||
		m["displayname"] != "Pepper" || m["device_id"] != "D1" || m["mac"] != "661a58a264624690bd365d3b848e5790d88c8aaf" {
		t.Errorf("body = %v", m)
	}
	if _, ok := m["user_type"]; ok {
		t.Error("empty user_type sent")
	}
	if _, ok := m["inhibit_login"]; ok {
		t.Error("inhibit_login sent when false")
	}
	if strings.Contains(string(r.body), "s3cret") {
		t.Error("shared secret sent in the body")
	}
}

func TestRegisterWithSharedSecretMethod(t *testing.T) {
	c, ft := newTestClient(t,
		fakeResp{body: `{"nonce":"n"}`},
		fakeResp{body: `{"user_id":"@b:example.org","home_server":"example.org"}`},
	)
	u, err := c.Users.RegisterWithSharedSecret(context.Background(), "k", SharedSecretRegistration{Username: "b", Password: "p", UserType: "bot", InhibitLogin: true})
	if err != nil || u.UserID != "@b:example.org" || u.AccessToken != "" {
		t.Fatalf("got %+v, %v", u, err)
	}
	m := bodyMap(t, ft.reqs[1].body)
	if m["user_type"] != "bot" || m["inhibit_login"] != true || m["admin"] != false || m["mac"] != RegistrationMAC("k", "n", SharedSecretRegistration{Username: "b", Password: "p", UserType: "bot"}) {
		t.Errorf("body = %v", m)
	}
}

func TestRegisterWithSharedSecretValidates(t *testing.T) {
	c, _ := newTestClient(t)
	long := strings.Repeat("é", 513) // 513 characters, Synapse's limit is 512
	for _, tc := range []struct {
		secret string
		r      SharedSecretRegistration
	}{
		{"", SharedSecretRegistration{Username: "a", Password: "hunter2"}},
		{"zq9", SharedSecretRegistration{Password: "hunter2"}},
		{"zq9", SharedSecretRegistration{Username: "a"}},
		{"zq9", SharedSecretRegistration{Username: "a\x00b", Password: "hunter2"}},
		{"zq9", SharedSecretRegistration{Username: "a", Password: "hunter2\x00"}},
		{"zq9", SharedSecretRegistration{Username: "a", Password: "hunter2", UserType: "x\x00"}},
		{"zq9", SharedSecretRegistration{Username: long, Password: "hunter2"}},
		{"zq9", SharedSecretRegistration{Username: "a\xff", Password: "hunter2"}},
		{"zq9", SharedSecretRegistration{Username: "a", Password: long}},
	} {
		_, err := c.Users.RegisterWithSharedSecret(context.Background(), tc.secret, tc.r)
		if err == nil {
			t.Errorf("accepted %q %+v", tc.secret, tc.r)
			continue
		}
		if tc.secret != "" && strings.Contains(err.Error(), tc.secret) || tc.r.Password != "" && strings.Contains(err.Error(), tc.r.Password) {
			t.Errorf("error leaks input: %v", err)
		}
	}
	// 512 characters of a two-byte rune is 1024 bytes and still allowed.
	if err := (SharedSecretRegistration{Username: strings.Repeat("é", 512), Password: "p"}).validate("k"); err != nil {
		t.Errorf("512 characters rejected: %v", err)
	}
}

func TestRegisterNoNonce(t *testing.T) {
	c, _ := newTestClient(t, fakeResp{body: `{}`})
	if _, err := c.Users.RegisterWithSharedSecret(context.Background(), "k", SharedSecretRegistration{Username: "a", Password: "p"}); err == nil {
		t.Error("missing nonce accepted")
	}
}

func TestRegisterBadBaseURL(t *testing.T) {
	if _, err := RegisterWithSharedSecret(context.Background(), "ftp://x", "k", SharedSecretRegistration{Username: "a", Password: "p"}); err == nil {
		t.Error("bad base URL accepted")
	}
}
