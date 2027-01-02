package twofa

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/CarlSinclair/csuit-libs/redis"
	"github.com/CarlSinclair/csuit-libs/redis/embedded"
)

func startRedis(t *testing.T, prefix string) {
	t.Helper()
	opts, stop, err := embedded.Start(prefix)
	if err != nil {
		t.Fatal(err)
	}
	redis.Configure(opts)
	redis.Init("")
	t.Cleanup(func() {
		redis.Close()
		stop()
	})
}

func TestProofSatisfied(t *testing.T) {
	startRedis(t, "tf-proof:")
	all := []Method{MethodTOTP, MethodTelegram, MethodEmail, MethodPasskey}
	for _, c := range []struct {
		name    string
		all     bool
		enabled []Method
		given   []Method
		code    bool
		want    bool
	}{
		{"email alone counts", false, []Method{MethodEmail}, []Method{MethodEmail}, false, true},
		{"nothing given", false, []Method{MethodEmail}, nil, false, false},
		{"email with authenticator", false, []Method{MethodTOTP, MethodEmail}, []Method{MethodEmail}, false, false},
		{"email with telegram", false, []Method{MethodTelegram, MethodEmail}, []Method{MethodEmail}, false, false},
		{"email with passkey", false, []Method{MethodEmail, MethodPasskey}, []Method{MethodEmail}, false, false},
		{"passkey given", false, []Method{MethodEmail, MethodPasskey}, []Method{MethodPasskey}, false, true},
		{"telegram given", false, all, []Method{MethodTelegram}, false, true},
		{"code with the form", false, all, nil, true, true},
		{"code given before", false, all, []Method{MethodTOTP}, false, true},
		{"code without authenticator", false, []Method{MethodEmail}, nil, true, false},
		{"all, email missing", true, all, []Method{MethodTelegram, MethodPasskey}, true, false},
		{"all, passkey missing", true, all, []Method{MethodTelegram, MethodEmail}, true, false},
		{"all given", true, all, []Method{MethodTelegram, MethodEmail, MethodPasskey}, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, m := range c.given {
				if err := MarkReauth(c.name, 7, m); err != nil {
					t.Fatal(err)
				}
			}
			got, err := Prefs{All: c.all}.ProofSatisfied(c.name, 7, c.enabled, c.code)
			if err != nil || got != c.want {
				t.Fatalf("got %v %v, want %v", got, err, c.want)
			}
			if got && !c.code {
				if again, err := (Prefs{All: c.all}).ProofSatisfied(c.name, 7, c.enabled, false); err != nil || again {
					t.Fatalf("a proof worked twice: %v %v", again, err)
				}
			}
		})
	}
}

func TestConfirmCode(t *testing.T) {
	startRedis(t, "tf-code:")
	methods := ConfirmMethods{TOTP: true}
	var lookup error
	h := ConfirmHost[int64]{
		Resolve:   func(http.ResponseWriter, *http.Request) (int64, bool) { return 7, true },
		UserID:    func(u int64) int64 { return u },
		Methods:   func(*http.Request, int64) (ConfirmMethods, error) { return methods, lookup },
		CheckCode: func(_ *http.Request, _ int64, code string) bool { return code == "RECOVERY" },
		Tenant:    func() string { return "code" },
		JSON:      func(w http.ResponseWriter, _ *http.Request, v any) { _ = json.NewEncoder(w).Encode(v) },
		Fail:      func(w http.ResponseWriter, _ *http.Request, status int, key string) { http.Error(w, key, status) },
	}
	post := func(method, code string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/code", strings.NewReader(url.Values{"code": {code}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.Code(w, r)
		return w
	}
	proven := func() bool {
		ok, err := TakeReauth("code", 7, MethodTOTP)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if w := post("GET", "RECOVERY"); w.Code != http.StatusMethodNotAllowed || proven() {
		t.Fatalf("GET: %d", w.Code)
	}
	if w := post("POST", "nope"); w.Code != http.StatusBadRequest || proven() {
		t.Fatalf("wrong code: %d", w.Code)
	}
	if w := post("POST", "RECOVERY"); w.Code != http.StatusOK || !proven() {
		t.Fatalf("right code: %d %s", w.Code, w.Body)
	}
	lookup = errors.New("database is down")
	if w := post("POST", "RECOVERY"); w.Code != http.StatusInternalServerError || proven() {
		t.Fatalf("failed lookup: %d", w.Code)
	}
	lookup, methods = nil, ConfirmMethods{Email: true}
	if w := post("POST", "RECOVERY"); w.Code != http.StatusBadRequest || proven() {
		t.Fatalf("no authenticator: %d", w.Code)
	}
	methods = ConfirmMethods{TOTP: true}
	last := 0
	for range 20 {
		last = post("POST", "nope").Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("guessing was not stopped: %d", last)
	}
}

func TestConfirmWithPassword(t *testing.T) {
	startRedis(t, "tf-action:")
	hash := "right"
	var lookup error
	s := &SignIn[int64]{
		ID:            func(u int64) int64 { return u },
		PasswordHash:  func(int64) string { return hash },
		CheckPassword: func(password, hash string) bool { return password == hash },
		Proof: func(*http.Request, int64) (Prefs, []Method, error) {
			return Prefs{}, []Method{MethodTOTP}, lookup
		},
		TOTPSecret:   func(int64) (string, error) { return "", nil },
		ClaimStep:    func(int64, int64) bool { return true },
		RecoveryCode: func(_ int64, code string) bool { return code == "RECOVERY" },
	}
	r := httptest.NewRequest("POST", "/", nil)
	for _, c := range []struct{ hash, password, code, want string }{
		{"right", "", "RECOVERY", "wrong_password"},
		{"right", "right", "", "proof_required"},
		{"right", "right", "nope", "invalid_code"},
		{"right", "right", "RECOVERY", ""},
		{"", "", "RECOVERY", ""},
	} {
		hash = c.hash
		if got := s.ConfirmWithPassword(r, 7, "action", c.password, c.code); got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
	lookup = errors.New("database is down")
	if got := s.Confirm(r, 7, "action", "RECOVERY"); got != "system_error" {
		t.Errorf("failed lookup: %q", got)
	}
	if asked, got := s.ConfirmReset(r, 7, "action", "RECOVERY"); !asked || got != "system_error" {
		t.Errorf("failed lookup on a reset: %v %q", asked, got)
	}
}
