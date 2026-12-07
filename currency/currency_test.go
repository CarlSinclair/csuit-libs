package currency

import (
	"errors"
	"testing"
	"time"
)

func TestCleanStep(t *testing.T) {
	cases := []struct {
		cents int64
		cur   string
		want  int64
	}{
		{3, "USD", 5},
		{1234, "USD", 1199},
		{1234, "BRL", 1190},
		{250000, "USD", 250000},
		{0, "USD", 0},
	}
	for _, c := range cases {
		if got := CleanStep(c.cents, c.cur); got != c.want {
			t.Errorf("CleanStep(%d,%s)=%d want %d", c.cents, c.cur, got, c.want)
		}
	}
}

func TestStrictRateAndDerive(t *testing.T) {
	Reset()
	oldFetch := Fetch
	t.Cleanup(func() { Fetch = oldFetch; Reset() })
	calls := 0
	Fetch = func(base string) (map[string]float64, error) {
		calls++
		return map[string]float64{"BRL": 5, "EUR": 0.8}, nil
	}
	r, err := StrictRate("USD", "BRL")
	if err != nil || r != 5 {
		t.Fatalf("USD->BRL=%v %v", r, err)
	}
	r, ok := Rate("BRL", "EUR")
	if !ok || r < 0.159 || r > 0.161 {
		t.Fatalf("derived BRL->EUR=%v %v", r, ok)
	}
	if calls != 1 {
		t.Fatalf("expected one fetch, got %d", calls)
	}
}

func TestStrictRateUnavailable(t *testing.T) {
	Reset()
	oldFetch := Fetch
	t.Cleanup(func() { Fetch = oldFetch; Reset() })
	Fetch = func(string) (map[string]float64, error) { return nil, errors.New("down") }
	if _, err := StrictRate("USD", "EUR"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
	cacheMu.Lock()
	cache["USD"] = snapshot{Base: "USD", Rates: map[string]float64{"USD": 1, "EUR": 0.9}, UpdatedAt: time.Now().Add(-100 * time.Hour)}
	cacheMu.Unlock()
	if _, err := StrictRate("USD", "EUR"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("stale beyond MaxStale must fail, got %v", err)
	}
}

func TestFormatProfiles(t *testing.T) {
	cases := []struct {
		cents int64
		cur   string
		want  string
	}{
		{123456, "BRL", "R$ 1.234,56"},
		{1000, "USD", "US$ 10.00"},
		{1000, "JPYX", "US$ 10.00"},
		{1000, "CHF", "CHF 10.00"},
	}
	for _, c := range cases {
		if got := Format(c.cents, c.cur); got != c.want {
			t.Errorf("Format(%d,%s)=%q want %q", c.cents, c.cur, got, c.want)
		}
	}
}

func TestRegisterProfileEnding(t *testing.T) {
	RegisterProfile("CHF", Profile{Ending: 95})
	defer RegisterProfile("CHF", Profile{})
	if got := CleanStep(1234, "CHF"); got != 1195 {
		t.Errorf("CHF ending 95: %d", got)
	}
	if got := CleanStep(1234, "USD"); got != 1199 {
		t.Errorf("USD ending 99: %d", got)
	}
}

func TestOverridesPrice(t *testing.T) {
	Reset()
	defer Reset()
	old := Fetch
	Fetch = func(base string) (map[string]float64, error) {
		return map[string]float64{"BRL": 5, "EUR": 0.9}, nil
	}
	defer func() { Fetch = old }()
	o, err := CleanOverrides(map[string]int64{"brl": 4990, "USD": 100, "EUR": 0, "xx": 0}, "USD")
	if err == nil {
		t.Fatalf("unsupported currency accepted: %v", o)
	}
	o, err = CleanOverrides(map[string]int64{"brl": 4990, "USD": 100, "EUR": 0}, "USD")
	if err != nil || len(o) != 1 || o["BRL"] != 4990 {
		t.Fatalf("clean: %v %v", o, err)
	}
	raw, _ := o.Encode()
	back, err := ParseOverrides(raw)
	if err != nil || back["BRL"] != 4990 {
		t.Fatalf("roundtrip: %v %v", back, err)
	}
	if q, ok := Price(1000, "USD", "BRL", o); !ok || !q.Override || q.Cents != 4990 || q.Currency != "BRL" {
		t.Errorf("override: %+v %v", q, ok)
	}
	if q, ok := Price(1000, "USD", "EUR", o); !ok || q.Override || q.Currency != "EUR" || q.Cents != 899 {
		t.Errorf("convert: %+v %v", q, ok)
	}
	if q, ok := Price(1000, "USD", "", nil); !ok || q.Cents != 1000 || q.Currency != "USD" {
		t.Errorf("base: %+v %v", q, ok)
	}
	if q, ok := Price(1000, "USD", "GBP", nil); ok || q.Currency != "USD" {
		t.Errorf("no rate must fall back to base: %+v %v", q, ok)
	}
	if _, err := ParseOverrides("{bad"); err == nil {
		t.Error("bad json accepted")
	}
}
