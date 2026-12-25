package uikit

import (
	"strings"
	"testing"
)

func TestSidebarMarksActiveAndEscapes(t *testing.T) {
	h := string(RenderSidebar(Sidebar{Home: "/d", Name: "<b>x</b>", Groups: []NavGroup{{Label: "Main", Items: []NavItem{{Label: "Home", Href: "/d", Icon: "home", Active: true}, {Label: "Other", Href: "/o"}}}}}))
	if !strings.Contains(h, `class="is-active" aria-current="page"`) || strings.Count(h, "is-active") != 1 {
		t.Fatalf("active marker wrong: %s", h)
	}
	if strings.Contains(h, "<b>x</b>") || !strings.Contains(h, "&lt;b&gt;") {
		t.Fatalf("name not escaped: %s", h)
	}
	if !strings.Contains(h, "/static/ui/ui-icons.svg#fa-home") {
		t.Fatalf("icon base default missing")
	}
}

func TestTopbarAccountAndSlot(t *testing.T) {
	h := string(RenderTopbar(Topbar{MenuLabel: "Menu", ThemeLabel: "Theme", HasSidebar: true, Extra: "<span id=\"slot\"></span>", Account: &Account{Name: "Ann", AriaLabel: "Account", Items: []MenuItem{{Label: "Settings", Href: "/s", Icon: "gear"}, {Divider: true}, {Label: "Out", Href: "/logout", Form: true, CSRF: "tok"}}}}))
	for _, want := range []string{`data-admin-sidebar-toggle`, `id="slot"`, `account-dropdown-divider`, `value="tok"`, `id="dswitch"`, `>Ann<`} {
		if !strings.Contains(h, want) {
			t.Fatalf("missing %q in %s", want, h)
		}
	}
	if strings.Contains(string(RenderTopbar(Topbar{})), "admin-topbar-nav-toggle") {
		t.Fatalf("toggle rendered without sidebar")
	}
}

func TestTopbarBrand(t *testing.T) {
	h := string(RenderTopbarStart(Topbar{Brand: &Brand{Href: "/", Logo: "/logo.svg", Name: "A<b"}}))
	if !strings.Contains(h, `<nav class="app-brand"><a href="/" aria-label="A&lt;b"><img src="/logo.svg" alt=""><span>A&lt;b</span></a></nav>`) {
		t.Fatalf("brand not rendered: %s", h)
	}
	if strings.Contains(string(RenderTopbar(Topbar{})), "app-brand") {
		t.Fatalf("brand rendered without one set")
	}
}

func TestTabsDefaultActiveAndPanelsWrapper(t *testing.T) {
	h := string(TabsStart(Tabs{ID: "s", Tabs: []Tab{{Key: "a", Label: "A"}, {Key: "b", Label: "B"}}})) + "<section></section>" + string(TabsEnd())
	if strings.Count(h, " checked") != 1 || !strings.Contains(h, `id="s-a" data-tab="a" checked`) {
		t.Fatalf("default tab not first: %s", h)
	}
	if strings.Count(h, "<div") != strings.Count(h, "</div>") {
		t.Fatalf("unbalanced: %s", h)
	}
	h2 := string(TabsStart(Tabs{ID: "s", Active: "b", Tabs: []Tab{{Key: "a", Label: "A"}, {Key: "b", Label: "B"}}}))
	if !strings.Contains(h2, `id="s-b" data-tab="b" checked`) {
		t.Fatalf("active key ignored")
	}
}

func TestSidebarEmptyLabelPlainAndEmptyGroupDropped(t *testing.T) {
	h := string(RenderSidebar(Sidebar{Name: "n", Groups: []NavGroup{{Items: []NavItem{{Label: "A", Href: "/a"}}}, {Label: "Gone"}, {Label: "G", Items: []NavItem{{Label: "B", Href: "/b"}}}}}))
	if strings.Count(h, "<details") != 1 || strings.Contains(h, "Gone") || strings.Count(h, "sidebar-group-links") != 2 {
		t.Fatalf("grouping wrong: %s", h)
	}
}
