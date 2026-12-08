package authkit

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestedStayLeavesTheBodyReadable(t *testing.T) {
	body := "captcha_id=abc&captcha_solution=42&stay=30d"
	r := httptest.NewRequest(http.MethodPost, "/api/widget/captcha/verify", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if got := requestedStay(r); got != "30d" {
		t.Fatalf("stay = %q", got)
	}
	left, err := io.ReadAll(r.Body)
	if err != nil || string(left) != body {
		t.Fatalf("body after stay lookup = %q, %v", left, err)
	}
}
