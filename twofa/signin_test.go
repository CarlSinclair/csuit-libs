package twofa

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/CarlSinclair/csuit-libs/redis"
	"github.com/CarlSinclair/csuit-libs/redis/embedded"
)

func TestSignInStep(t *testing.T) {
	opts, stop, err := embedded.Start("tf-signin:")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	redis.Configure(opts)
	redis.Init("")
	defer redis.Close()

	prefs := Prefs{}
	issued := 0
	s := &SignIn[int64]{
		NewToken:      func(id int64) (string, error) { return "tok", nil },
		Parse:         func(string) (int64, error) { return 7, nil },
		Load:          func(id int64) (int64, error) { return id, nil },
		ID:            func(u int64) int64 { return u },
		Methods:       func(*http.Request, int64) (Prefs, []Method) { return prefs, []Method{MethodTOTP, MethodEmail} },
		PasswordHash:  func(int64) string { return "right" },
		CheckPassword: func(pw, hash string) bool { return pw == hash },
		TOTPSecret:    func(int64) (string, error) { return "", nil },
		ClaimStep:     func(int64, int64) bool { return true },
		RecoveryCode:  func(_ int64, code string) bool { return code == "RECOVERY" },
		Issue: func(w http.ResponseWriter, r *http.Request, u int64) (string, string) {
			issued++
			return "/home", ""
		},
		Paths: func(*http.Request) (string, string) { return "/step", "/login" },
		Fail:  func(w http.ResponseWriter, r *http.Request, to, key string) { http.Redirect(w, r, to+"?e="+key, 303) },
	}
	post := func(h http.HandlerFunc, cookie bool, form url.Values) string {
		r := httptest.NewRequest("POST", "/step", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie {
			r.AddCookie(&http.Cookie{Name: PendingCookie, Value: "tok"})
		}
		w := httptest.NewRecorder()
		h(w, r)
		return w.Header().Get("Location")
	}
	enter := func(via Via) (string, bool) {
		w := httptest.NewRecorder()
		s.Enter(w, httptest.NewRequest("POST", "/login", nil), 7, via)
		return w.Header().Get("Location"), strings.Contains(w.Header().Get("Set-Cookie"), PendingCookie+"=tok")
	}

	if to := post(s.Code, false, url.Values{"code": {"RECOVERY"}}); to != "/login?e=session_expired" || issued != 0 {
		t.Fatalf("no pending sign-in -> %s", to)
	}
	if to, set := enter(ViaPassword); to != "/step" || !set || issued != 0 {
		t.Fatalf("password sign-in -> %s cookie=%v", to, set)
	}
	if to := post(s.Password, true, url.Values{"password": {"right"}}); to != "/step" || issued != 0 {
		t.Fatalf("the password cannot be both steps -> %s", to)
	}
	if to := post(s.Code, true, url.Values{"code": {"000000"}}); to != "/step?e=invalid_code" {
		t.Fatalf("wrong code -> %s", to)
	}
	if to := post(s.Code, true, url.Values{"code": {"RECOVERY"}}); to != "/home" || issued != 1 {
		t.Fatalf("recovery code -> %s", to)
	}
	if to, _ := enter(ViaMagic); to != "/step" {
		t.Fatalf("magic link -> %s", to)
	}
	if to := post(s.Password, true, url.Values{"password": {"wrong"}}); to != "/step?e=invalid_credentials" {
		t.Fatalf("wrong password -> %s", to)
	}
	if to := post(s.Password, true, url.Values{"password": {"right"}}); to != "/home" || issued != 2 {
		t.Fatalf("password after a magic link -> %s", to)
	}
	enter(ViaPassword)
	last := ""
	for i := 0; i < stepAttempts; i++ {
		last = post(s.Code, true, url.Values{"code": {"000000"}})
	}
	if last != "/step?e=too_many_attempts" {
		t.Fatalf("attempts are limited per person -> %s", last)
	}
	if to := post(s.Code, true, url.Values{"code": {"RECOVERY"}}); to != "/step?e=too_many_attempts" || issued != 2 {
		t.Fatalf("a right code does not get past the limit -> %s", to)
	}
	off := false
	prefs = Prefs{Require: &off}
	if to, _ := enter(ViaPassword); to != "/home" || issued != 3 {
		t.Fatalf("no second step wanted -> %s", to)
	}
}
