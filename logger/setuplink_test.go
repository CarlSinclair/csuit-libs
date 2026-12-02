package logger

import (
	"strings"
	"testing"
)

func TestSetupLinkMarkerKeepsToken(t *testing.T) {
	f := createRedactingFormatter()
	kept := f(LevelInfo, "x.go", 1, SetupLinkMarker+"link=https://a/auth/verify?token=Abc123_-xyz")
	if !strings.Contains(kept, "token=Abc123_-xyz") {
		t.Fatalf("marked line lost its token: %s", kept)
	}
	redacted := f(LevelInfo, "x.go", 1, "link=https://a/auth/verify?token=Abc123_-xyz")
	if strings.Contains(redacted, "Abc123") {
		t.Fatalf("unmarked line leaked its token: %s", redacted)
	}
}
