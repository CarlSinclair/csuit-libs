package appui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func compile(t *testing.T, body string, rules *RuleSet) *Page {
	t.Helper()
	p, err := Compile([]byte("<!doctype html><html lang=ar dir=rtl><head><title>T</title><meta name=csrf-token content=tok></head><body>"+body+"</body></html>"), "/here?x=1", rules)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func find(p *Page, ok func(*Node) bool) *Node {
	var out *Node
	p.Walk(func(n *Node) bool {
		if out == nil && ok(n) {
			out = n
		}
		return true
	})
	return out
}

func byName(p *Page, name string) *Node {
	return find(p, func(n *Node) bool { return n.Name == name })
}

func TestPage(t *testing.T) {
	p := compile(t, `<main><h1>Orders</h1><p>Two <strong>open</strong></p>
		<table><thead><tr><th>No</th><th>Who</th></tr></thead><tbody><tr><td>7</td><td><a href="/orders/7">Ann</a></td></tr></tbody></table>
		<a class="btn" href="#new">Add</a>
		<div class="modal" id="new"><div class="modal-content"><h2>New order</h2><form method="post" action="/orders"><input type="hidden" name="csrf_token" value="tok">
			<label for="who">Who</label><input id="who" name="who" required maxlength="9"><select name="kind"><option value="a">A</option><option value="b" selected>B</option></select><button type="submit">Save</button></form></div></div>
		<script>alert(1)</script></main>`, nil)
	if p.Title != "Orders" || p.CSRF != "tok" || p.Lang != "ar" || !p.RTL || !p.Public {
		t.Errorf("page: %+v", p)
	}
	if n := find(p, func(n *Node) bool { return n.T == Table }); n == nil || len(n.Cols) != 2 || len(n.Rows) != 1 {
		t.Errorf("table: %+v", n)
	}
	if n := find(p, func(n *Node) bool { return n.T == Button && n.Action.Do == OpenKind }); n == nil || n.Action.Target != "new" {
		t.Errorf("button: %+v", n)
	}
	s := p.Sheets["new"]
	if s.Title != "New order" || len(s.Nodes) != 1 || s.Nodes[0].T != Form || s.Nodes[0].URL != "/orders" {
		t.Fatalf("sheet: %+v", s)
	}
	if n := byName(p, "who"); n == nil || n.Label != "Who" || !n.Required || n.MaxLen != 9 {
		t.Errorf("field: %+v", n)
	}
	if n := byName(p, "kind"); n == nil || n.T != Select || len(n.Options) != 2 || !n.Options[1].On {
		t.Errorf("choice: %+v", n)
	}
	if len(p.Unhandled) != 0 {
		t.Errorf("unhandled: %q", p.Unhandled)
	}
}

func TestRules(t *testing.T) {
	body := `<main><button type="button" data-remove="5">Remove</button><div id="chart">x</div><p class="gone">gone</p></main>`
	if p := compile(t, body, nil); len(p.Unhandled) != 1 {
		t.Errorf("a button only a script knows is not reported: %q", p.Unhandled)
	}
	p := compile(t, body, &RuleSet{
		Drop:    []string{".gone"},
		Buttons: []ButtonRule{{Sel: "[data-remove]", Do: func(n *html.Node) *Action { return &Action{Do: Call, URL: "/x/" + Attr(n, "data-remove")} }}},
		Nodes:   []NodeRule{{Sel: "#chart", Do: func(*html.Node, *Compiler) []*Node { return []*Node{{T: "chart"}} }}},
	})
	if len(p.Unhandled) != 0 || len(p.Nodes) != 2 || p.Nodes[0].Action.URL != "/x/5" || p.Nodes[1].T != "chart" {
		t.Errorf("rules: %q %+v", p.Unhandled, p.Nodes)
	}
}

func TestDownloadKeepsItsName(t *testing.T) {
	p := compile(t, `<main><a class="btn" href="data:text/plain,abc" download="a.conf">Get</a></main>`, nil)
	if a := p.Nodes[0].Action; a.Do != Download || a.Name != "a.conf" || a.Href != "data:text/plain,abc" {
		t.Errorf("download: %+v", a)
	}
}

func TestSplitPhoneIsOneField(t *testing.T) {
	p := compile(t, `<main><form method="post" action="/a"><div class="form-group"><label>Phone</label><div class="phone-input-group" data-hidden-id="ph"><span>+</span><input type="tel" class="phone-country-code" aria-label="Country"><input type="tel" class="phone-national" required></div><input type="hidden" id="ph" name="phone" value="+15550100"></div><button>Go</button></form></main>`, nil)
	n := find(p, func(n *Node) bool { return n.Kind == "phone" })
	if n == nil || n.T != Input || n.Name != "phone" || n.Value != "+15550100" || n.Label != "Phone" || !n.Required {
		t.Errorf("phone: %+v", n)
	}
	if n := find(p, func(n *Node) bool { return n.Kind == "tel" || n.T == Hidden }); n != nil {
		t.Errorf("left over: %+v", n)
	}
}

func TestTileKeepsTextsApart(t *testing.T) {
	p := compile(t, `<main><a class="card stat-card" href="/x"><span class="muted">Open</span><strong>4</strong></a></main>`, nil)
	texts := 0
	p.Walk(func(n *Node) bool {
		if n.T == Text {
			texts++
		}
		return true
	})
	if texts != 2 {
		t.Errorf("tile: %d texts in %+v", texts, p.Nodes)
	}
}

func TestShowWhen(t *testing.T) {
	p := compile(t, `<main><form method="post" action="/a"><input name="kind"><div class="b"><input name="b"></div><button>Go</button></form></main>`,
		&RuleSet{Prepare: []func(*html.Node, *Page){func(doc *html.Node, _ *Page) { ShowWhen(doc, ".b", "kind", "x", "y") }}})
	n := find(p, func(n *Node) bool { return n.When != nil })
	if n == nil || n.When.Field != "kind" || len(n.When.Values) != 2 {
		t.Errorf("when: %+v", n)
	}
}

// ask runs one answer of a handler through the middleware.
func ask(t *testing.T, rules *RuleSet, method, path string, app bool, h http.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "https://shop.example"+path, nil)
	r.Host = "shop.example"
	if app {
		r.Header.Set("Accept", ContentType)
	}
	w := httptest.NewRecorder()
	Middleware(rules)(h).ServeHTTP(w, r)
	return w
}

func object(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	got := map[string]any{}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, w.Body)
	}
	return got
}

func TestMiddlewarePages(t *testing.T) {
	page := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("<html><body><main><h1>Gone</h1></main></body></html>"))
	}
	if w := ask(t, nil, "GET", "/a", false, page); !strings.HasPrefix(w.Body.String(), "<html>") {
		t.Errorf("a browser gets %s", w.Body)
	}
	w := ask(t, nil, "GET", "/a", true, page)
	if w.Code != http.StatusNotFound || w.Header().Get("Content-Type") != ContentType || object(t, w)["title"] != "Gone" {
		t.Errorf("the app gets %d %s", w.Code, w.Body)
	}
	for target, want := range map[string]map[string]any{
		"/login":                     {"go": "/login"},
		"https://shop.example/a?b=1": {"go": "/a?b=1"},
		"https://pay.example/x":      {"outside": "https://pay.example/x"},
	} {
		w := ask(t, nil, "POST", "/a", true, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target, http.StatusSeeOther) })
		got := object(t, w)
		for k, v := range want {
			if w.Code != http.StatusOK || got[k] != v || w.Header().Get("Location") != "" {
				t.Errorf("redirect to %s: %d %v", target, w.Code, got)
			}
		}
	}
	w = ask(t, nil, "GET", "/a", true, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "javascript:alert(1)", http.StatusSeeOther)
	})
	if w.Code != http.StatusBadGateway {
		t.Errorf("a script as an address: %d %s", w.Code, w.Body)
	}
	w = ask(t, nil, "GET", "/f", true, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/csv")
		_, _ = w.Write([]byte("a,b"))
	})
	if w.Body.String() != "a,b" {
		t.Errorf("a file: %s", w.Body)
	}
}

func TestMiddlewareAnswers(t *testing.T) {
	rules := &RuleSet{
		Answers: []AnswerRule{
			{Path: "/api/*", Do: func(_ *http.Request, got map[string]any) *Page {
				if Items(got, "items") == nil {
					return nil
				}
				return &Page{Title: Str(Items(got, "items")[0], "name")}
			}},
		},
		Problem: func(_ *http.Request, got map[string]any) string { return strings.ToUpper(Str(got, "error")) },
	}
	say := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}
	}
	got := object(t, ask(t, rules, "GET", "/api/a?q=1", true, say(200, `[{"name":"Ann"}]`)))
	if got["title"] != "Ann" || got["over"] != true || got["url"] != "/api/a?q=1" {
		t.Errorf("a list as a page: %v", got)
	}
	if w := ask(t, rules, "GET", "/api/a", true, say(200, `{"n":12345678901234567}`)); w.Body.String() != `{"n":12345678901234567}` {
		t.Errorf("an answer without a page: %s", w.Body)
	}
	w := ask(t, rules, "POST", "/api/a", true, say(409, `{"error":"taken","items":[{"name":"x"}]}`))
	if got := object(t, w); w.Code != 409 || got["message"] != "TAKEN" || got["title"] != nil {
		t.Errorf("a refusal: %d %v", w.Code, got)
	}
	if got := object(t, ask(t, rules, "POST", "/b", true, say(200, `{"ok":false,"error":"no"}`))); got["message"] != "NO" {
		t.Errorf("a refusal with 200: %v", got)
	}
	if w := ask(t, rules, "GET", "/api/a", false, say(200, `[{"name":"Ann"}]`)); w.Body.String() != `[{"name":"Ann"}]` {
		t.Errorf("a browser gets %s", w.Body)
	}
}

func TestRefusal(t *testing.T) {
	tr := func(k string) string {
		return map[string]string{"system_error": "Failed", "slot_taken": "Taken"}[k] + strings.Repeat(k, map[string]int{"other": 1}[k])
	}
	for in, want := range map[string]string{
		`{"error":"slot_taken"}`:          "Taken",
		`{"error":"other"}`:               "Failed",
		`{"error":"Already a sentence."}`: "",
		`{"message":"m","error":"x"}`:     "",
		`{}`:                              "Failed",
	} {
		got := map[string]any{}
		if err := json.Unmarshal([]byte(in), &got); err != nil {
			t.Fatal(err)
		}
		if s := Refusal(tr, got); s != want {
			t.Errorf("%s: %q, not %q", in, s, want)
		}
	}
}

func TestDuplicates(t *testing.T) {
	d := Duplicates{Path: "/dup", Target: "target_id", T: func(*http.Request) func(string) string { return func(k string) string { return k } },
		List: func(_ func(string) string, got map[string]any) []Suspect {
			var out []Suspect
			for _, x := range Items(got, "items") {
				out = append(out, Suspect{Flag: Str(x, "id"), Name: "A", CandidateID: "9", Candidate: "B"})
			}
			return out
		},
		Sides: func(func(string) string, map[string]any) []DuplicateSide {
			return []DuplicateSide{{ID: 4, Name: "A"}, {ID: 9, Name: "B"}}
		}}
	rules := &RuleSet{Answers: d.Rules()}
	say := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}
	}
	page := func(path, body string) *Page {
		p := &Page{}
		if err := json.Unmarshal(ask(t, rules, "GET", path, true, say(body)).Body.Bytes(), p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := page("/dup/pending-count", `{"pending":0}`); len(p.Nodes) != 0 {
		t.Errorf("a banner for nothing: %+v", p.Nodes)
	}
	if p := page("/dup/pending-count", `{"pending":2}`); len(p.Nodes) != 1 {
		t.Errorf("banner: %+v", p.Nodes)
	}
	p := page("/dup/list", `{"items":[{"id":3},{"id":4}]}`)
	if n := byName(p, "resolutions.n1.flag_id:int"); n == nil || n.Value != "4" {
		t.Errorf("list: %+v", n)
	}
	if n := byName(p, "resolutions.n0.target_id:int?"); n == nil || n.Value != "9" || n.When.Field != "resolutions.n0.action" {
		t.Errorf("target: %+v", n)
	}
	n := find(page("/dup/detail?id=3", `{"a":1}`), func(n *Node) bool { return n.Action != nil && n.Action.Do == Call })
	if n == nil || !strings.Contains(mustJSON(t, n.Action.Body), `"target_id":4`) {
		t.Errorf("detail: %+v", n)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func only(t *testing.T, body, css string) []*Node {
	t.Helper()
	p, err := Compile([]byte("<html><body><main>"+body+"</main></body></html>"), "/x", &RuleSet{Style: ReadStyle([]byte(css))})
	if err != nil {
		t.Fatal(err)
	}
	return p.Nodes
}

func TestRows(t *testing.T) {
	filters := only(t, `<form method="GET" action="/x" class="bar"><div class="form-group"><label>From</label><input type="date" name="a"></div><div class="form-group"><label>To</label><input type="date" name="b"></div></form>`, ".bar{display:flex;gap:4px}")
	if f := filters[0]; f.T != Form || len(f.Children) != 1 || f.Children[0].T != Line || len(f.Children[0].Children) != 2 {
		t.Errorf("filters = %+v", f.Children)
	}
	stacked := only(t, `<div class="bar"><a class="btn" href="/a">A</a><a class="btn" href="/b">B</a></div>`, ".bar{display:flex;flex-direction:column}")
	if len(stacked) != 2 || stacked[0].T != Button {
		t.Errorf("a column became %+v", stacked[0])
	}
	strip := only(t, `<div class="flex"><a class="btn" href="/x?c=1">A</a><a class="btn" href="/x?c=2">B</a><a class="btn" href="/x?c=3">C</a></div>`, "")
	if strip[0].T != Line || strip[0].Kind != "strip" {
		t.Errorf("strip = %+v", strip[0])
	}
	pic := only(t, `<div class="logo"><img src="/l.png" alt="Shop"></div><p>x</p>`, ".logo img{height:16px}")
	if pic[0].T != Image || pic[0].Size != 16 {
		t.Errorf("logo = %+v", pic[0])
	}
}

func TestCellHint(t *testing.T) {
	list := only(t, `<table><thead><tr><th>Name</th><th>Tabs</th></tr></thead><tbody><tr><td>A</td><td><input type="checkbox" class="tswitch-input" name="on" value="1" title="What it does"></td></tr></tbody></table>`, "")
	k := list[0].Rows[0].Cells[1][0]
	if k.Label != "Tabs" || k.Help == nil || k.Help.Hint != "What it does" {
		t.Errorf("switch = %+v", k)
	}
}

func TestSmallControls(t *testing.T) {
	got := only(t, `<form method="POST" action="/x"><div class="form-group"><label><input type="checkbox" name="days" value="1" checked> Mon</label><label><input type="checkbox" name="days" value="2"> Tue</label></div>
		<label for="s">Sandbox</label><input type="checkbox" id="s" name="s" value="1">
		<button type="submit" class="btn"><svg><use href="/i.svg#fa-check"></use></svg> Save</button></form>`, "")
	p := &Page{Nodes: got}
	if n := byName(p, "days"); n == nil || n.T != Radio || !n.Multiple || len(n.Options) != 2 || !n.Options[0].On || n.Options[1].On {
		t.Errorf("days = %+v", n)
	}
	if n := byName(p, "s"); n == nil || n.T != Switch {
		t.Errorf("a lone box = %+v", n)
	}
	if n := find(p, func(n *Node) bool { return n.T == Button }); n == nil || n.Kind != "icon" || n.Label != "Save" {
		t.Errorf("save = %+v", n)
	}
}

func TestSigned(t *testing.T) {
	serve := func(in bool) map[string]any {
		h := Middleware(&RuleSet{Signed: SignedBy(func(*http.Request) (int64, string, bool, error) { return 1, "", in, nil })})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			if _, err := w.Write([]byte("<html><body><main><p>x</p></main></body></html>")); err != nil {
				t.Error(err)
			}
		}))
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		r.Header.Set("Accept", ContentType)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return object(t, w)
	}
	if serve(true)["public"] == true || serve(false)["public"] != true {
		t.Error("a page without a menu is public only to those not signed in")
	}
}

func TestForward(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	if Forward(w, r, "/login") || w.Body.Len() != 0 {
		t.Fatal("a browser was sent on")
	}
	r.Header.Set("Accept", ContentType)
	if !Forward(w, r, "/login") || !strings.Contains(w.Body.String(), `"go":"/login"`) || w.Header().Get("Content-Type") != ContentType {
		t.Fatalf("answer = %s", w.Body.String())
	}
}
