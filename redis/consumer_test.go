package redis

import (
	"testing"
	"time"
)

func TestItemsOfADeadListenerGoBackInOrder(t *testing.T) {
	mr := start(t)
	mr.SAdd("t:cq:consumers", "dead", "busy")
	mr.Set("t:cq:alive:busy", "1")
	mr.Lpush("t:cq:processing:dead", "first")
	mr.Lpush("t:cq:processing:dead", "second")
	mr.Lpush("t:cq:processing:busy", "untouched")
	mr.Lpush("t:cq", "third")

	missing, err := requeueDead("cq", nil)
	if err != nil || !missing["dead"] || missing["busy"] {
		t.Fatalf("first look: missing=%v err=%v", missing, err)
	}
	if l, _ := mr.List("t:cq:processing:dead"); len(l) != 2 {
		t.Fatal("items were taken on the first look")
	}
	if missing, err = requeueDead("cq", missing); err != nil || len(missing) != 0 {
		t.Fatalf("second look: missing=%v err=%v", missing, err)
	}
	for _, want := range []string{"first", "second", "third"} {
		raw, ok, err := Dequeue("cq", time.Second)
		if err != nil || !ok || string(raw) != want {
			t.Fatalf("got %q ok=%v err=%v, want %q", raw, ok, err, want)
		}
	}
	if l, _ := mr.List("t:cq:processing:busy"); len(l) != 1 {
		t.Fatal("items of a live listener were taken")
	}
	if ok, _ := mr.SIsMember("t:cq:consumers", "dead"); ok {
		t.Fatal("the dead listener is still registered")
	}
}

func TestListenerThatCameBackIsNotRobbed(t *testing.T) {
	mr := start(t)
	mr.Set("t:cq:alive:x", "1")
	mr.Lpush("t:cq:processing:x", "mine")
	n, err := requeueDeadScript.Run(Ctx, Client(), []string{"t:cq:alive:x", "t:cq:processing:x", "t:cq", "t:cq:consumers"}, "x").Int()
	if err != nil || n != -1 || mr.Exists("t:cq") {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestDequeueAnnouncesTheListener(t *testing.T) {
	mr := start(t)
	mr.Lpush("t:aq", "x")
	if _, ok, err := DequeueReliable("aq", time.Second); err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if ok, _ := mr.SIsMember("t:aq:consumers", consumerID); !ok || !mr.Exists("t:aq:alive:"+consumerID) {
		t.Fatal("listener took an item without being registered")
	}
}
