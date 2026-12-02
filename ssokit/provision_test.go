package ssokit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProvisionRoundTrip(t *testing.T) {
	var seen Profile
	h := ProvisionHandler(func(r *http.Request, raw string) (Claims, error) {
		if raw != "good" {
			return Claims{}, errors.New("bad token")
		}
		c := Claims{}
		c.RegisteredClaims.Subject = ProvisionSubject
		return c, nil
	}, func(_ context.Context, p Profile) (string, error) {
		seen = p
		if p.UID == "9" {
			return "", ErrGone{UID: p.UID}
		}
		return "42", nil
	}, Hooks{})
	srv := httptest.NewServer(h)
	defer srv.Close()
	ctx := context.Background()

	uid, err := Provision(ctx, srv.URL, "good", Profile{Sub: "7", Email: "a@b.c", TelegramID: 5})
	if err != nil || uid != "42" || seen.Email != "a@b.c" || seen.TelegramID != 5 {
		t.Fatalf("uid=%q err=%v seen=%+v", uid, err, seen)
	}
	if _, err := Provision(ctx, srv.URL, "forged", Profile{Sub: "7"}); err == nil {
		t.Fatal("a forged token was accepted")
	}
	_, err = Provision(ctx, srv.URL, "good", Profile{Sub: "7", UID: "9"})
	var gone ErrGone
	if !errors.As(err, &gone) {
		t.Fatalf("a missing local user should report ErrGone, got %v", err)
	}
}

func TestEraseExportAndLink(t *testing.T) {
	verify := func(r *http.Request, raw string) (Claims, error) {
		if raw != "good" {
			return Claims{}, errors.New("bad token")
		}
		c := Claims{}
		c.RegisteredClaims.Subject = ProvisionSubject
		return c, nil
	}
	var erased string
	hooks := Hooks{
		Erase:  func(_ context.Context, uid string) error { erased = uid; return nil },
		Export: func(_ context.Context, uid string) (map[string]any, error) { return map[string]any{"uid": uid}, nil },
	}
	prov := httptest.NewServer(ProvisionHandler(verify, func(context.Context, Profile) (string, error) { return "x", nil }, hooks))
	defer prov.Close()
	exp := httptest.NewServer(ExportHandler(verify, hooks))
	defer exp.Close()
	ctx := context.Background()

	if _, err := Provision(ctx, prov.URL, "good", Profile{Sub: "1", UID: "8", Status: StatusErase}); err != nil || erased != "8" {
		t.Fatalf("erase did not reach the hook: erased=%q err=%v", erased, err)
	}
	if _, err := Provision(ctx, prov.URL, "good", Profile{Sub: "1", Status: StatusErase}); err == nil {
		t.Fatal("erase without a local id must be refused")
	}
	out, err := Export(ctx, exp.URL, "good", "8")
	if err != nil || out["uid"] != "8" {
		t.Fatalf("export=%v err=%v", out, err)
	}
	if _, err := Export(ctx, exp.URL, "forged", "8"); err == nil {
		t.Fatal("export accepted a forged token")
	}
	noHooks := httptest.NewServer(ExportHandler(verify, Hooks{}))
	defer noHooks.Close()
	if _, err := Export(ctx, noHooks.URL, "good", "8"); err == nil {
		t.Fatal("an app without an export hook must not answer")
	}
}
