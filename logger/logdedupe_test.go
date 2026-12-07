package logger

import (
	"strings"
	"testing"
	"time"
)

func resetDedupe(t *testing.T) *time.Time {
	t.Helper()
	dedupeMu.Lock()
	dedupeState = map[string]*dedupeEntry{}
	dedupeMu.Unlock()
	now := time.Unix(1_700_000_000, 0)
	dedupeNow = func() time.Time { return now }
	t.Cleanup(func() { dedupeNow = time.Now })
	return &now
}

func TestDedupeCollapsesRepeats(t *testing.T) {
	now := resetDedupe(t)
	if _, ok := dedupeLogLine(LevelError, "a.go", 1, "dial tcp [::1]:9736: refused"); !ok {
		t.Fatal("first must emit")
	}
	for i := 0; i < 50; i++ {
		*now = now.Add(time.Second)
		if _, ok := dedupeLogLine(LevelError, "a.go", 1, "dial tcp [::1]:9736: refused"); ok {
			t.Fatalf("repeat %d inside window must be suppressed", i)
		}
	}
	*now = now.Add(time.Minute)
	out, ok := dedupeLogLine(LevelError, "a.go", 1, "dial tcp [::1]:9736: refused")
	if !ok || !strings.Contains(out, "repeated 50 more times") {
		t.Fatalf("want summary, got %q ok=%v", out, ok)
	}
}

func TestDedupeNormalizesNumbersAndKeepsInfo(t *testing.T) {
	now := resetDedupe(t)
	dedupeLogLine(LevelWarn, "a.go", 2, "timeout after 12ms")
	*now = now.Add(time.Second)
	if _, ok := dedupeLogLine(LevelWarn, "a.go", 2, "timeout after 97ms"); ok {
		t.Fatal("numbers must not defeat dedupe")
	}
	for i := 0; i < 3; i++ {
		if _, ok := dedupeLogLine(LevelInfo, "a.go", 3, "request served"); !ok {
			t.Fatal("info must never be deduped")
		}
	}
}

func TestDedupeWindowBacksOffAndResets(t *testing.T) {
	now := resetDedupe(t)
	dedupeLogLine(LevelError, "a.go", 4, "boom")
	*now = now.Add(30 * time.Second)
	dedupeLogLine(LevelError, "a.go", 4, "boom")
	*now = now.Add(31 * time.Second)
	if _, ok := dedupeLogLine(LevelError, "a.go", 4, "boom"); !ok {
		t.Fatal("window end must emit")
	}
	*now = now.Add(time.Hour)
	out, ok := dedupeLogLine(LevelError, "a.go", 4, "boom")
	if !ok || strings.Contains(out, "repeated") {
		t.Fatalf("after quiet period must reset, got %q", out)
	}
}
