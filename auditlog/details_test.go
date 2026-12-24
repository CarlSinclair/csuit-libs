package auditlog

import (
	"context"
	"testing"
)

func TestChange(t *testing.T) {
	o, n := Change(`{"payment_method_old":"cash","payment_method":"card","discount_cents_old":0,"discount_cents_new":500,"old_stock":3,"new_stock":5,"x":1}`)
	if o != "discount_cents: 0\nstock: 3\npayment_method: cash" || n != "discount_cents: 500\nstock: 5\npayment_method: card" {
		t.Fatalf("got %q / %q", o, n)
	}
	if o, n := Change(`{"before":{"name":"a","n":1},"after":{"name":"b","n":1}}`); o != "name: a" || n != "name: b" {
		t.Fatalf("before and after: %q / %q", o, n)
	}
	if o, n := Change("not json"); o != "" || n != "" {
		t.Fatal("plain text details must give no change")
	}
}

func TestHumanizerText(t *testing.T) {
	h := Humanizer{Money: func(c int64) string { return "R$" }, Skip: func(k string, _ any) bool { return k == "hidden" }}
	got := h.Text(`{"before":{"a":1,"b":2},"after":{"a":1,"b":3},"total_cents":500,"ok":true,"hidden":1,"client_id":7,"list":["x","y"],"obj":{"k":"v"}}`)
	want := "B: 2 → 3\nClient: 7\nList: \n  - x\n  - y\nObj: \n  K: v\nOk: Yes\nTotal: R$"
	if got != want {
		t.Fatalf("got %q", got)
	}
	if got := h.Text("plain"); got != "plain" {
		t.Fatalf("plain text: %q", got)
	}
}

func TestPartialActionAndLiteralWildcards(t *testing.T) {
	db := testDB(t)
	if _, err := db.Exec(Schema("sqlite")); err != nil {
		t.Fatal(err)
	}
	z := &Lazy{Config: func() Config { return Config{DB: db, TimeUnix: true, Silent: true} }}
	id := z.Store(Entry{UserID: 1, Action: "auth.login", EntityID: "a_b!"})
	z.Store(Entry{UserID: 1, Action: "order_paid", EntityID: "axb"})
	if id == 0 {
		t.Fatal("entry not stored")
	}
	l, err := z.Log()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []Filter{{ActionLike: "LOG"}, {Q: "a_b"}, {Q: "b!"}, {ID: id}, {ResourceType: "auth"}} {
		got, total, err := l.List(context.Background(), f, 10, 0)
		if err != nil || total != 1 || got[0].ID != id {
			t.Fatalf("%+v: total=%d err=%v", f, total, err)
		}
	}
}
