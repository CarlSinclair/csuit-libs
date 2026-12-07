package notifykit

import "testing"

func TestMain(m *testing.M) {
	SetCategories("security", "billing", "orders", "courses", "bookings")
	m.Run()
}

func TestSetCategoriesKeepsOtherLast(t *testing.T) {
	SetCategories("b", "a", "other", "b", " ")
	got := Categories()
	if len(got) != 3 || got[0] != "b" || got[1] != "a" || got[2] != CatOther {
		t.Fatalf("categories = %v", got)
	}
	if NormalizeCategory("zzz") != CatOther || Rank("a") != 1 || Rank("zzz") != 2 {
		t.Fatalf("normalize or rank wrong")
	}
	SetCategories("security", "billing", "orders", "courses", "bookings")
}
