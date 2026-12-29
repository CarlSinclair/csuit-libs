package selfbackup

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	cases := []struct {
		s    Settings
		want error
	}{
		{Settings{Mode: ModeHosted}, nil},
		{Settings{Mode: ModeSelfHosted}, ErrRepoRequired},
		{Settings{Mode: ModeSelfHosted, RepoURL: "r"}, ErrTokenRequired},
		{Settings{Mode: ModeSelfHosted, RepoURL: "r", Token: "t"}, ErrPassphraseRequired},
		{Settings{Mode: ModeSelfHosted, RepoURL: "r", Token: "t", Passphrase: "short"}, ErrPassphraseWeak},
		{Settings{Mode: ModeSelfHosted, RepoURL: "r", Token: "t", Passphrase: "Str0ng-Passphrase!"}, nil},
	}
	for i, c := range cases {
		if got := c.s.Validate(); !errors.Is(got, c.want) {
			t.Errorf("case %d: got %v want %v", i, got, c.want)
		}
	}
}

func TestSaveBlankClears(t *testing.T) {
	store := map[string]string{KeyToken: "old"}
	h := &Handler{Get: func(k string) string { return store[k] }, Set: func(v map[string]string) error {
		for k, x := range v {
			store[k] = x
		}
		return nil
	}}
	form := url.Values{KeyMode: {ModeHosted}, KeyToken: {""}}
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.Save(w, r)
	if w.Code != 200 || store[KeyToken] != "" {
		t.Fatalf("code=%d token=%q", w.Code, store[KeyToken])
	}
}

func TestSaveKeepsFieldsThatWereNotSent(t *testing.T) {
	store := map[string]string{KeyToken: "old", KeyPassphrase: "phrase"}
	h := &Handler{Get: func(k string) string { return store[k] }, Set: func(v map[string]string) error {
		for k, x := range v {
			store[k] = x
		}
		return nil
	}}
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(url.Values{KeyMode: {ModeHosted}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.Save(w, r)
	if w.Code != 200 || store[KeyToken] != "old" || store[KeyPassphrase] != "phrase" {
		t.Fatalf("code=%d store=%v", w.Code, store)
	}
}

func TestPanelShowsValuesAndPlaceholder(t *testing.T) {
	out := string(Panel(PanelOptions{Action: "/a", Settings: Settings{Mode: ModeSelfHosted, RepoURL: "https://x/y.git", Token: "tok"}}))
	for _, want := range []string{RepoPlaceholder, `value="https://x/y.git"`, `value="tok"`, `value="master"`, "data-swap"} {
		if !strings.Contains(out, want) {
			t.Errorf("panel missing %q", want)
		}
	}
}

func TestTenantPrefix(t *testing.T) {
	if got := TenantPrefix("https://Admin.Shop.example.com/x", ""); got != "admin.shop.example.com" {
		t.Fatal(got)
	}
	if TenantPrefix("", "") != "default" {
		t.Fatal("default")
	}
}
