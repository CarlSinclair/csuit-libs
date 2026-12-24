package httpkit

import (
	"net/http/httptest"
	"testing"
)

func TestInternalSecret(t *testing.T) {
	r := httptest.NewRequest("POST", "/internal/x", nil)
	t.Setenv("INTERNAL_API_SECRET", "")
	if InternalSecretOK(r) {
		t.Fatal("an unset secret must never match")
	}
	t.Setenv("INTERNAL_API_SECRET", "abc")
	if InternalSecretOK(r) {
		t.Fatal("a request without the header must not match")
	}
	r.Header.Set(InternalSecretHeader, " abc ")
	if !InternalSecretOK(r) {
		t.Fatal("the right secret was refused")
	}
	if InternalSecretMatches(r, "abd") {
		t.Fatal("a wrong secret matched")
	}
}
