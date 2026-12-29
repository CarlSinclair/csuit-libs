package uikit

import (
	"strings"
	"testing"
)

func TestModuleList(t *testing.T) {
	out := string(ModuleList(ModuleListData{App: "demoapp", Lang: "en", Action: "/modules", CSRFName: "csrf_token", CSRFValue: "tok", Rows: []ModuleRow{
		{Key: "alerts", Label: "Alerts", Hint: "Alerts hint", Field: "enable_alerts", On: true},
		{Key: "events", Label: "Events", Field: "enable_events", Disabled: "Needs the storefront"},
		{Key: "branches", Label: "Branches", Link: "/branches"},
		{Key: "finance", Label: "Finance", Locked: true, Price: "$9"},
		{Key: "video", Label: "Video", Locked: true},
		{Key: "radio", Label: "Radio", Locked: true, Soon: true},
	}}))
	for _, want := range []string{
		`action="/modules"`, `value="tok"`,
		`id="module-alerts" name="enable_alerts" value="1" aria-label="Alerts" checked`,
		`data-hint-body="Alerts hint"`,
		`disabled aria-disabled="true"`, `title="Needs the storefront"`,
		`<a href="/branches" class="btn btn-sm btn-secondary btn-icon-only" title="Go to settings" aria-label="Go to settings: Branches">`,
		`href="/upgrade?feature=finance" class="btn btn-secondary btn-sm">$9 / month`,
		`href="/billing" class="btn btn-secondary btn-sm">Change plan`,
		"Coming soon",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("list misses %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "feature=radio") {
		t.Error("a module that is not on sale links to its offer")
	}
}
