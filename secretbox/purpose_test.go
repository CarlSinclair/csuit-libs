package secretbox

import (
	"errors"
	"testing"
)

func mustKey(t *testing.T) string {
	t.Helper()
	k, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestPurposeLabels(t *testing.T) {
	key := mustKey(t)
	ring, err := ParseKeyring(key)
	if err != nil {
		t.Fatal(err)
	}
	own, _ := ring.SealFor("cfg/a", "one")
	shared, _ := ring.SealFor("", "two")
	if v, err := ring.OpenFor("cfg/a", own); err != nil || v != "one" {
		t.Fatalf("own label: %q %v", v, err)
	}
	if v, err := ring.OpenFor("cfg/a", shared); err != nil || v != "two" {
		t.Fatalf("shared label: %q %v", v, err)
	}
	if _, err := ring.OpenFor("cfg/b", own); !errors.Is(err, ErrAuth) {
		t.Fatalf("another purpose opened the value: %v", err)
	}
	if only, err := ring.OpensOnlyShared("cfg/a", shared); err != nil || !only {
		t.Fatalf("shared value not reported: %v %v", only, err)
	}
	if only, err := ring.OpensOnlyShared("cfg/a", own); err != nil || only {
		t.Fatalf("own value reported: %v %v", only, err)
	}
	if v, err := OpenWithKey("cfg/a", "plain", "not a key"); err != nil || v != "plain" {
		t.Fatalf("unsealed value: %q %v", v, err)
	}
}

func TestEnvKeyRefreshesOnce(t *testing.T) {
	stale, fresh := mustKey(t), mustKey(t)
	t.Setenv("TEST_SECRET_KEY", stale)
	asked := 0
	e := &EnvKey{Name: "TEST_SECRET_KEY", Refresh: func() (string, error) { asked++; return fresh, nil }}
	sealed, err := SealWithKey("cfg/a", "one", fresh)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := e.Open("cfg/a", sealed); err != nil || v != "one" {
		t.Fatalf("after a refresh: %q %v", v, err)
	}
	other, _ := SealWithKey("cfg/a", "one", stale)
	if _, err := e.Open("cfg/a", other); !WrongKey(err) {
		t.Fatalf("a value of a dropped key: %v", err)
	}
	if asked != 1 {
		t.Fatalf("asked %d times, want 1 within the interval", asked)
	}
	if err := e.Reload("bad"); err == nil {
		t.Fatal("a bad key was accepted")
	}
	if v, err := e.Open("cfg/a", sealed); err != nil || v != "one" {
		t.Fatalf("a bad reload replaced the key: %q %v", v, err)
	}
}

func TestEnvKeyMissing(t *testing.T) {
	t.Setenv("TEST_SECRET_KEY", "")
	key := mustKey(t)
	e := &EnvKey{Name: "TEST_SECRET_KEY"}
	sealed, _ := SealWithKey("", "x", key)
	if _, err := e.Open("", sealed); !errors.Is(err, ErrNoKey) {
		t.Fatalf("missing key: %v", err)
	}
	e.Refresh = func() (string, error) { return key, nil }
	if v, err := e.Open("", sealed); err != nil || v != "x" {
		t.Fatalf("missing key after a refresh: %q %v", v, err)
	}
}
