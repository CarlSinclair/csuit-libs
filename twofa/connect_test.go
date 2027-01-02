package twofa

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CarlSinclair/csuit-libs/authkit"
	"github.com/CarlSinclair/csuit-libs/redis"
)

func TestConnectGate(t *testing.T) {
	startRedis(t, "tf-connect:")
	var enabled []Method
	var lookup error
	s := &SignIn[int64]{
		ID:           func(u int64) int64 { return u },
		Proof:        func(*http.Request, int64) (Prefs, []Method, error) { return Prefs{}, enabled, lookup },
		TOTPSecret:   func(int64) (string, error) { return "", nil },
		ClaimStep:    func(int64, int64) bool { return true },
		RecoveryCode: func(_ int64, code string) bool { return code == "RECOVERY" },
	}
	g := ConnectGate[int64]{SignIn: s, Tenant: func() string { return "one" }, Cookie: "sess"}
	request := func(sid string, issued int64) *http.Request {
		r := httptest.NewRequest("POST", "/", nil)
		if sid != "" {
			v, err := authkit.SignHS256("secret", map[string]any{"sid": sid, "iat": issued, "exp": time.Now().Add(time.Hour).Unix()})
			if err != nil {
				t.Fatal(err)
			}
			r.AddCookie(&http.Cookie{Name: "sess", Value: v})
		}
		return r
	}
	mine := request("a", 1)

	for _, none := range [][]Method{nil, {MethodEmail}} {
		enabled = none
		if !g.Open(mine, 7) || s.ConfirmConnect(mine, 7, "one", "") != "" {
			t.Errorf("%v: asked although nothing better than email is connected", none)
		}
	}
	for _, m := range []Method{MethodTOTP, MethodTelegram, MethodPasskey} {
		enabled = []Method{MethodEmail, m}
		if g.Open(mine, 7) || s.ConfirmConnect(mine, 7, "one", "") == "" {
			t.Errorf("%s connected: not asked", m)
		}
	}

	enabled = []Method{MethodTOTP}
	if key := g.Unlock(mine, 7, "nope"); key == "" || g.Open(mine, 7) {
		t.Errorf("wrong code opened the gate: %q", key)
	}
	if key := g.Unlock(request("", 0), 7, "RECOVERY"); key != "system_error" {
		t.Errorf("no session: %q", key)
	}
	if key := g.Unlock(mine, 7, "RECOVERY"); key != "" || !g.Open(mine, 7) {
		t.Errorf("right code: %q", key)
	}
	if !g.Open(request("a", 2), 7) {
		t.Error("renewing the cookie closed the gate")
	}
	other := g
	other.Tenant = func() string { return "two" }
	if g.Open(request("b", 1), 7) || g.Open(mine, 8) || other.Open(mine, 7) {
		t.Error("open for another session, account or tenant")
	}

	lookup = errors.New("database is down")
	if g.Open(mine, 7) || g.Unlock(mine, 7, "RECOVERY") != "system_error" {
		t.Error("a failed lookup must keep the gate closed")
	}
	lookup = nil
	redis.Close()
	if g.Open(mine, 7) {
		t.Error("open without Redis")
	}
}
