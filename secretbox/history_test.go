package secretbox

import (
	"errors"
	"testing"
)

func memStore() (History, map[string]string) {
	m := map[string]string{}
	return History{
		Get: func(k string) string { return m[k] },
		Set: func(k, v string) error { m[k] = v; return nil },
	}, m
}

func TestSaveStashesOldValue(t *testing.T) {
	s, m := memStore()
	if err := s.Save("k", "one"); err != nil {
		t.Fatal(err)
	}
	if s.Has("k") {
		t.Fatal("first save must not create history")
	}
	if err := s.Save("k", "two"); err != nil {
		t.Fatal(err)
	}
	if m["k"] != "two" || s.Previous("k") != "one" {
		t.Fatalf("got %v", m)
	}
	if err := s.Save("k", "two"); err != nil || s.Previous("k") != "one" {
		t.Fatalf("unchanged save must keep history: %v %v", err, m)
	}
	if err := s.Restore("k"); err != nil || m["k"] != "one" {
		t.Fatalf("restore: %v %v", err, m)
	}
}

func TestRestoreWithoutHistory(t *testing.T) {
	s, _ := memStore()
	if err := s.Restore("k"); !errors.Is(err, ErrNoPrevious) {
		t.Fatalf("want ErrNoPrevious, got %v", err)
	}
}

func TestSetFailureIsReported(t *testing.T) {
	boom := errors.New("boom")
	s := History{Get: func(string) string { return "old" }, Set: func(string, string) error { return boom }}
	if err := s.Save("k", "new"); !errors.Is(err, boom) {
		t.Fatalf("want boom, got %v", err)
	}
}
