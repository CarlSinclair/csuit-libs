package appui

import (
	"strings"
	"testing"

	"encoding/json"
)

func TestLockedSegmentOpensItsOffer(t *testing.T) {
	p := compile(t, `<div class="form-group"><label>Discount</label><div class="seg-toggle">
<label><input type="radio" name="d" value="none" checked><span>None</span></label>
<label><input type="radio" name="d" value="amount"><span>Amount</span></label>
<a href="/upgrade?feature=smart_discounts" class="seg-locked" title="Preset"><svg class="icon"><use href="/x.svg#fa-lock"></use></svg><span>Preset</span></a>
<label><input type="radio" name="d" value="coupon"><span>Coupon</span></label></div></div>`, nil)
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Amount"`, `"Coupon"`, `"Preset"`, `/upgrade?feature=smart_discounts`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}
