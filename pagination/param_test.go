package pagination

import (
	"net/http/httptest"
	"testing"
)

func TestBuildParamKeepsOtherQueryAndUsesTheParam(t *testing.T) {
	r := httptest.NewRequest("GET", "/bot?bot_id=3&page=2&vpage=4", nil)
	if got := PageFromParam(r, "vpage"); got != 4 {
		t.Fatalf("PageFromParam vpage = %d, want 4", got)
	}
	if got := PageFromRequest(r); got != 2 {
		t.Fatalf("PageFromRequest = %d, want 2", got)
	}
	v := BuildParam(r, "vpage", 4, 9, 5)
	if v == nil || v.NextURL != "?bot_id=3&page=2&vpage=5" || v.PrevURL != "?bot_id=3&page=2&vpage=3" {
		t.Fatalf("view = %+v", v)
	}
	if BuildParam(r, "vpage", 1, 0, 5) != nil {
		t.Fatalf("zero pages must yield no view")
	}
	if got := BuildParam(httptest.NewRequest("GET", "/x", nil), "", 1, 3, 5).NextURL; got != "?page=2" {
		t.Fatalf("empty param NextURL = %q, want ?page=2", got)
	}
}
