package passkeys

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestApps(t *testing.T) {
	cert := strings.TrimSuffix(strings.Repeat("AB:", 32), ":")
	s := &Service{DisplayName: "x", Apps: []App{{"com.example.app", cert}, {"com.example.broken", "12"}}}
	r := httptest.NewRequest(http.MethodGet, "https://shop.example"+AssetLinksPath, nil)
	w := httptest.NewRecorder()
	s.AssetLinks(w, r)
	if b := w.Body.String(); !strings.Contains(b, `"com.example.app"`) || !strings.Contains(b, cert) || strings.Contains(b, "broken") {
		t.Fatalf("asset links: %s", b)
	}
	wa, err := s.rpFor(r)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"https://shop.example", "android:apk-key-hash:q6urq6urq6urq6urq6urq6urq6urq6urq6urq6urq6s"}
	if !slices.Equal(wa.Config.RPOrigins, want) {
		t.Fatalf("origins %v", wa.Config.RPOrigins)
	}
}
