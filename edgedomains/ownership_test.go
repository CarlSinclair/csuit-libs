package edgedomains

import (
	"context"
	"net"
	"strings"
	"testing"
)

var own = Ownership{Namespace: "acme"}

func TestChallengeBoundToTenantAndHost(t *testing.T) {
	k := []byte("key")
	a, _ := own.ChallengeValue(k, "t1", "Shop.Example.com.")
	b, _ := own.ChallengeValue(k, "t1", "shop.example.com")
	c, _ := own.ChallengeValue(k, "t2", "shop.example.com")
	d, _ := own.ChallengeValue(k, "t1", "other.example.com")
	e, _ := own.ChallengeValue([]byte("other"), "t1", "shop.example.com")
	if a != b || a == c || a == d || a == e || !strings.HasPrefix(a, "acme=") {
		t.Fatalf("challenge not bound: %s %s %s %s %s", a, b, c, d, e)
	}
	if _, err := own.ChallengeValue(nil, "t1", "x.com"); err == nil {
		t.Fatal("empty key must fail")
	}
	if own.ChallengeName("Shop.Example.com.") != "_acme.shop.example.com" {
		t.Fatal(own.ChallengeName("Shop.Example.com."))
	}
}

func TestVerifyOwnership(t *testing.T) {
	prev := lookupTXT
	t.Cleanup(func() { lookupTXT = prev })
	k := []byte("key")
	want, _ := own.ChallengeValue(k, "t1", "x.example.com")
	cases := []struct {
		name string
		recs []string
		err  error
		ok   bool
		fail bool
	}{
		{"match", []string{"v=spf1", want}, nil, true, false},
		{"other tenant value", []string{"acme=deadbeef"}, nil, false, false},
		{"not found", nil, &net.DNSError{IsNotFound: true}, false, false},
		{"temporary", nil, &net.DNSError{IsTemporary: true}, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lookupTXT = func(ctx context.Context, name string) ([]string, error) {
				if name != "_acme.x.example.com" {
					t.Fatalf("looked up %q", name)
				}
				return c.recs, c.err
			}
			ok, err := own.Verify(context.Background(), k, "t1", "x.example.com")
			if ok != c.ok || (err != nil) != c.fail {
				t.Fatalf("ok=%v err=%v", ok, err)
			}
		})
	}
}
