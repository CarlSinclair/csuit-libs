package logger

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnresolvedExeKeepsStableSymlinkPath(t *testing.T) {
	base := t.TempDir()
	rel := filepath.Join(base, "releases", "r1")
	if err := os.MkdirAll(rel, 0o755); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(base, "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(rel, "bin")
	if err := os.WriteFile(real, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(app, "bin")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(link)
	if err != nil {
		t.Fatal(err)
	}
	if got := unresolvedExe(resolved, link); got != link {
		t.Fatalf("want stable path %s, got %s", link, got)
	}
	if got := unresolvedExe(resolved, "bin"); got != resolved {
		t.Fatalf("relative argv0 must fall back to resolved exe, got %s", got)
	}
	other := filepath.Join(base, "other")
	if err := os.WriteFile(other, []byte("y"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := unresolvedExe(resolved, other); got != resolved {
		t.Fatalf("argv0 pointing at a different file must be ignored, got %s", got)
	}
}
