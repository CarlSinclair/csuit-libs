package ssokit

import (
	"context"
	"errors"
	"testing"
)

type fakeStore struct {
	byID        map[int64]*Account
	deactivated []int64
	emails      map[int64]string
	chats       map[int64]int64
}

func (f *fakeStore) adapter() *Adapter {
	return &Adapter{
		Name: "fake",
		Find: func(_ context.Context, id int64) (*Account, error) { return f.byID[id], nil },
		FindByEmail: func(_ context.Context, email string) (*Account, error) {
			for _, a := range f.byID {
				if a.Email == email {
					return a, nil
				}
			}
			return nil, nil
		},
		Allowed:     func(a *Account) bool { return a.Role != "customer" },
		SetEmail:    func(_ context.Context, id int64, e string) error { f.emails[id] = e; return nil },
		SetTelegram: func(_ context.Context, id, c int64) error { f.chats[id] = c; return nil },
		Deactivate:  func(_ context.Context, id int64) error { f.deactivated = append(f.deactivated, id); return nil },
	}
}

func TestAdapterProvision(t *testing.T) {
	f := &fakeStore{
		byID:   map[int64]*Account{1: {ID: 1, Email: "a@x.io", Role: "admin"}, 2: {ID: 2, Email: "b@x.io", Role: "staff"}, 3: {ID: 3, Email: "c@x.io", Role: "customer"}},
		emails: map[int64]string{},
		chats:  map[int64]int64{},
	}
	a := f.adapter()
	ctx := context.Background()

	uid, err := a.provision(ctx, Profile{Sub: "s", UID: "1", Email: "New@X.io", TelegramID: 9})
	if err != nil || uid != "1" || f.emails[1] != "new@x.io" || f.chats[1] != 9 {
		t.Fatalf("uid=%q err=%v emails=%v chats=%v", uid, err, f.emails, f.chats)
	}
	if _, err := a.provision(ctx, Profile{Sub: "s", UID: "1", Email: "b@x.io"}); err != nil || f.emails[1] != "new@x.io" {
		t.Fatalf("an email owned by another user must not be taken: err=%v emails=%v", err, f.emails)
	}
	if _, err := a.provision(ctx, Profile{Sub: "s", UID: "99"}); !errors.As(err, new(ErrGone)) {
		t.Fatalf("an unknown uid must be ErrGone, got %v", err)
	}
	if _, err := a.provision(ctx, Profile{Sub: "s", UID: "abc"}); !errors.As(err, new(ErrGone)) {
		t.Fatalf("a malformed uid must be ErrGone, got %v", err)
	}
	if _, err := a.provision(ctx, Profile{Sub: "s", UID: "3"}); err == nil {
		t.Fatal("a role the app does not allow must be refused")
	}
	if _, err := a.provision(ctx, Profile{Sub: "s", UID: "2", Status: StatusDisabled}); err != nil || len(f.deactivated) != 1 || f.deactivated[0] != 2 {
		t.Fatalf("disabled must deactivate: err=%v deactivated=%v", err, f.deactivated)
	}
	if _, err := a.provision(ctx, Profile{Sub: "s"}); err == nil {
		t.Fatal("no uid and no email must be refused")
	}
	if uid, err := a.provision(ctx, Profile{Sub: "s", Email: "b@x.io"}); err != nil || uid != "2" {
		t.Fatalf("a first provision must match by verified email: uid=%q err=%v", uid, err)
	}
	if _, err := a.provision(ctx, Profile{Sub: "s", Email: "none@x.io"}); err == nil {
		t.Fatal("an unknown email must not create an account")
	}
}

func TestSharedStrings(t *testing.T) {
	for _, l := range []string{"en", "pt-br", "ja", "xx"} {
		m := Strings("Acme")(l)
		for _, k := range []string{KeyFailed, KeyNoUser, KeyButton} {
			if m[k] == "" {
				t.Fatalf("%s is missing %s", l, k)
			}
		}
	}
}
