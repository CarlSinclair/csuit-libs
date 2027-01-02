package account

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CarlSinclair/csuit-libs/twofa"
	"github.com/pquerna/otp/totp"
)

func TestTokenSignIn(t *testing.T) {
	k := newKit(t)
	hash, err := hashPassword("Correct-Horse-7battery")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.setPassword(7, hash); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api", nil)
	if _, err := k.PasswordToken(r, "a@example.com", "nope"); AsRefusal(err).Key != "invalid_login" {
		t.Fatalf("wrong password: %v", err)
	}
	g, err := k.PasswordToken(r, "a@example.com", "Correct-Horse-7battery")
	if err != nil || g.Session == "" || g.Step != "" {
		t.Fatalf("sign in: %+v %v", g, err)
	}
	cur, err := k.Current(nil, k.FromToken(r, g.Session))
	if err != nil || cur == nil || cur.ID != 7 {
		t.Fatalf("current: %+v %v", cur, err)
	}
	if fresh, ok, err := k.RefreshToken(r, g.Session); err != nil || !ok || fresh == "" {
		t.Fatalf("refresh: %q %v %v", fresh, ok, err)
	}
	if err := k.RevokeSession(r.Context(), 7, cur.SID); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := k.RefreshToken(r, g.Session); ok || err != nil {
		t.Fatalf("revoked session still refreshes: %v %v", ok, err)
	}
}

func TestTokenStep(t *testing.T) {
	k := newKit(t)
	r := httptest.NewRequest("POST", "/api", nil)
	secret, qr, err := k.BeginTOTP(7)
	if err != nil || qr == "" {
		t.Fatalf("begin: %v", err)
	}
	if _, err := k.EnableTOTP(r, 7, "000"); AsRefusal(err).Key != "invalid_code" {
		t.Fatalf("bad enrolment code: %v", err)
	}
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	codes, err := k.EnableTOTP(r, 7, code)
	if err != nil || len(codes) != recoveryCodeNum {
		t.Fatalf("enable: %d %v", len(codes), err)
	}
	g, err := k.SignInToken(r, Subject{ID: 7, Email: "a@example.com"}, twofa.ViaMagic)
	if err != nil || g.Session != "" || g.Step == "" {
		t.Fatalf("a link must not skip the second factor: %+v %v", g, err)
	}
	if _, err := k.StepToken(r, g.Step, "WRONG-CODE"); AsRefusal(err).Key != "invalid_code" {
		t.Fatalf("bad step code: %v", err)
	}
	done, err := k.StepToken(r, g.Step, codes[0])
	if err != nil || done.Session == "" {
		t.Fatalf("recovery code: %+v %v", done, err)
	}
	if err := k.ConfirmWith(r, 7, "", codes[0]); AsRefusal(err).Key != "auth_failed" {
		t.Fatalf("used recovery code accepted again: %v", err)
	}
	if err := k.ConfirmWith(r, 7, "", codes[1]); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if err := k.DisableTOTP(r, 7); err != nil {
		t.Fatal(err)
	}
}

func TestConfirmByEmail(t *testing.T) {
	k := newKit(t)
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("X-Stay", "90d")
	g, err := k.SignInToken(r, Subject{ID: 7, Email: "a@example.com"}, twofa.ViaMagic)
	if err != nil || g.Session == "" {
		t.Fatalf("sign in: %+v %v", g, err)
	}
	in := k.FromToken(httptest.NewRequest("POST", "/", nil), g.Session)

	k.cfg.BaseURL = func() string { return "https://example.com" }
	k.cfg.Mail = func(_, _, _, _, _, _ string) error { return errors.New("mail down") }
	if err := k.ConfirmWith(in, 7, "", ""); AsRefusal(err).Key != "email_failed" {
		t.Fatalf("mail failure: %v", err)
	}
	link := ""
	k.cfg.Mail = func(_, _, _, _, l, _ string) error { link = l; return nil }
	for range 2 {
		if err := k.ConfirmWith(in, 7, "", ""); AsRefusal(err).Key != "confirm_email" {
			t.Fatalf("before the link was opened: %v", err)
		}
	}
	_, token, _ := strings.Cut(link, "?t=")
	if !twofa.ApproveEmailLink(token) {
		t.Fatalf("link %q not approved", link)
	}
	other, err := k.SignInToken(httptest.NewRequest("POST", "/", nil), Subject{ID: 7, Email: "a@example.com"}, twofa.ViaMagic)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.ConfirmWith(k.FromToken(httptest.NewRequest("POST", "/", nil), other.Session), 7, "", ""); err == nil {
		t.Fatal("another session used the confirmation")
	}
	if err := k.ConfirmWith(in, 7, "", ""); err != nil {
		t.Fatalf("after the link was opened: %v", err)
	}
	for range 10 {
		err = k.ConfirmWith(in, 7, "", "")
	}
	if AsRefusal(err).Key != "too_many" {
		t.Fatalf("rate limit: %v", err)
	}
}

func TestNativeProof(t *testing.T) {
	all := []twofa.Method{twofa.MethodTOTP, twofa.MethodTelegram, twofa.MethodEmail, twofa.MethodPasskey}
	for _, c := range []struct {
		all     bool
		enabled []twofa.Method
		want    twofa.Method
	}{
		{false, all, twofa.MethodTOTP},
		{false, all[1:], twofa.MethodTelegram},
		{false, all[2:], twofa.MethodPasskey},
		{false, all[2:3], twofa.MethodEmail},
		{true, all[2:3], twofa.MethodEmail},
		{true, all[:3], twofa.MethodPasskey},
	} {
		if got := nativeProof(twofa.Prefs{All: c.all}, c.enabled); got != c.want {
			t.Errorf("all=%v %v: asked for %s, want %s", c.all, c.enabled, got, c.want)
		}
	}
}
