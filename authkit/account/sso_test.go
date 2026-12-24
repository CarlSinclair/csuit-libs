package account

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/CarlSinclair/csuit-libs/accountkit"
	"github.com/CarlSinclair/csuit-libs/ssokit"
)

// TestCentralAccountCalls plays CSuit: it prepares, updates, disables, exports
// and erases the local account the way the central accounts service does.
func TestCentralAccountCalls(t *testing.T) {
	k := newKit(t)
	kid, priv, err := ssokit.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssokit.NewSigner(kid, priv)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := hex.DecodeString(priv)
	if err != nil {
		t.Fatal(err)
	}
	key := ed25519.PrivateKey(raw)
	if len(raw) == ed25519.SeedSize {
		key = ed25519.NewKeyFromSeed(raw)
	}
	jwks, err := ssokit.JWKS(map[string]ed25519.PublicKey{kid: key.Public().(ed25519.PublicKey)})
	if err != nil {
		t.Fatal(err)
	}
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(jwks) }))
	defer issuer.Close()

	client, err := ssokit.NewInternal(issuer.URL, "app", "secret", "app.test")
	if err != nil {
		t.Fatal(err)
	}
	var guard error
	data, err := accountkit.New(accountkit.Config{
		Identity:      func(*http.Request) (accountkit.Subject, error) { return accountkit.Subject{}, nil },
		CheckPassword: func(accountkit.Subject, string) bool { return false },
		Guard:         func(context.Context, accountkit.Subject) error { return guard },
		Delete: func(_ context.Context, s accountkit.Subject) error {
			_, err := k.db.Exec(`DELETE FROM users WHERE id=?`, s.ID)
			return err
		},
		RevokeAll:    func(*http.Request, accountkit.Subject, bool) error { return nil },
		ClearSession: func(http.ResponseWriter) {},
		Export: func(_ context.Context, s accountkit.Subject) (map[string]any, error) {
			return map[string]any{"id": s.ID}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	k.MountSSO(mux, SSO{Client: client, Data: data, Create: func(r *http.Request, email, lang string) (int64, error) {
		if lang != "en" {
			return 0, ssokit.ErrUnsupported
		}
		res, err := k.db.Exec(`INSERT INTO users(email, created_at) VALUES(?, 'x')`, email)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}})
	app := httptest.NewServer(mux)
	defer app.Close()

	ctx := context.Background()
	bearer, err := signer.Sign(ssokit.NewClaims(issuer.URL, "app", ssokit.ProvisionSubject, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	call := func(p ssokit.Profile) (string, error) { return ssokit.Provision(ctx, app.URL, bearer, p) }
	row := func(id string) (email, sub string) {
		if err := k.db.QueryRow(`SELECT email, sso_sub FROM users WHERE id=?`, id).Scan(&email, &sub); err != nil {
			t.Fatalf("user %s: %v", id, err)
		}
		return email, sub
	}

	if _, err := ssokit.Provision(ctx, app.URL, "forged", ssokit.Profile{Sub: "11", Email: "a@example.com"}); err == nil {
		t.Fatal("an unsigned call was accepted")
	}
	if uid, err := call(ssokit.Profile{Sub: "11", Email: "a@example.com", EmailVerified: true, Lang: "en"}); err != nil || uid != "7" {
		t.Fatalf("existing account: %q %v", uid, err)
	}
	uid, err := call(ssokit.Profile{Sub: "12", Email: "new@example.com", EmailVerified: true, Lang: "en"})
	if err != nil || uid == "7" {
		t.Fatalf("new account: %q %v", uid, err)
	}
	for name, p := range map[string]ssokit.Profile{
		"no address":            {Sub: "13", Lang: "en"},
		"address held by other": {Sub: "13", Email: "a@example.com", Lang: "en"},
		"needs the browser":     {Sub: "13", Email: "later@example.com", Lang: "xx"},
	} {
		if _, err := call(p); !errors.Is(err, ssokit.ErrUnsupported) {
			t.Fatalf("%s must be left to the sign-in: %v", name, err)
		}
	}

	if _, err := call(ssokit.Profile{Sub: "11", UID: "7", Email: "b@example.com", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	if email, sub := row("7"); email != "b@example.com" || sub != "11" {
		t.Fatalf("update: %q %q", email, sub)
	}

	rr := httptest.NewRecorder()
	if err := k.Issue(rr, httptest.NewRequest("GET", "/", nil), Subject{ID: 7}); err != nil {
		t.Fatal(err)
	}
	signedIn := httptest.NewRequest("GET", "/", nil)
	for _, c := range rr.Result().Cookies() {
		signedIn.AddCookie(c)
	}
	if _, err := call(ssokit.Profile{Sub: "11", UID: "7", Status: ssokit.StatusDisabled}); err != nil {
		t.Fatal(err)
	}
	if cur, _ := k.Current(nil, signedIn); cur != nil {
		t.Fatal("a disabled account kept its session")
	}
	if _, sub := row("7"); sub != "" {
		t.Fatal("a disabled account kept its hold on the local one")
	}

	id, _ := strconv.ParseInt(uid, 10, 64)
	if out, err := ssokit.Export(ctx, app.URL, bearer, uid); err != nil || out["id"] != float64(id) {
		t.Fatalf("export: %v %v", out, err)
	}
	guard = errors.New("not now")
	if _, err := call(ssokit.Profile{Sub: "12", UID: uid, Status: ssokit.StatusErase}); err == nil {
		t.Fatal("a refused deletion was reported as done")
	}
	guard = nil
	for range 2 {
		if _, err := call(ssokit.Profile{Sub: "12", UID: uid, Status: ssokit.StatusErase}); err != nil {
			t.Fatalf("erase: %v", err)
		}
	}
	if _, err := call(ssokit.Profile{Sub: "12", UID: uid, Status: "active"}); err == nil || errors.Is(err, ssokit.ErrUnsupported) {
		t.Fatalf("an erased account must be reported as gone: %v", err)
	}
}
