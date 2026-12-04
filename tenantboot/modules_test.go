package tenantboot

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequireModuleBlocksDisabled(t *testing.T) {
	withLive(t, &Bootstrap{Features: map[string]bool{"api": true, "qr": false}})
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }
	for key, want := range map[string]int{"api": http.StatusNoContent, "qr": http.StatusForbidden, "missing": http.StatusForbidden} {
		rec := httptest.NewRecorder()
		RequireModule(key, ok)(rec, httptest.NewRequest("GET", "/", nil))
		if rec.Code != want {
			t.Fatalf("module %s: got %d want %d", key, rec.Code, want)
		}
	}
}

func TestRequireModuleOpenWithoutCatalog(t *testing.T) {
	withLive(t, nil)
	rec := httptest.NewRecorder()
	RequireModule("qr", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("stand-alone install must have every module, got %d", rec.Code)
	}
}

func TestTruthy(t *testing.T) {
	for v, want := range map[string]bool{"1": true, " TRUE ": true, "Yes": true, "on": true, "": false, "0": false, "off": false, "no": false, "2": false} {
		if got := Truthy(v); got != want {
			t.Fatalf("Truthy(%q) got %v want %v", v, got, want)
		}
	}
}

func TestBypassPaymentReadsSecret(t *testing.T) {
	for v, want := range map[string]bool{"1": true, "true": true, "on": true, "": false, "0": false, "no": false} {
		t.Setenv("BYPASS_PAYMENT", v)
		if got := BypassPayment(); got != want {
			t.Fatalf("BYPASS_PAYMENT=%q got %v want %v", v, got, want)
		}
	}
}
