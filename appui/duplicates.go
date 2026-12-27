package appui

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Suspect is one pair of records that may be the same.
type Suspect struct{ Flag, Name, CandidateID, Candidate, Reason string }

// DuplicateSide is one of the two records compared.
type DuplicateSide struct {
	ID    int64
	Name  string
	Nodes []*Node
}

// Duplicates describes the review of suspected duplicate records, kept at Path
// with /pending-count, /list, /detail and /apply below it.
type Duplicates struct {
	Path string
	// Suffix ends the keys of the texts that differ from those of customers.
	Suffix string
	// Target is the member of a decision that names the record to keep.
	Target string
	// Candidate is the key of the word for the other record, else duplicates_candidate.
	Candidate string
	Find      Find
	T         func(*http.Request) func(string) string
	List      func(t func(string) string, got map[string]any) []Suspect
	Sides     func(t func(string) string, got map[string]any) []DuplicateSide
}

func (d Duplicates) Rules() []AnswerRule {
	return []AnswerRule{{Path: d.Path + "/pending-count", Do: d.banner}, {Path: d.Path + "/list", Do: d.list}, {Path: d.Path + "/detail", Do: d.detail}}
}

func (d Duplicates) banner(r *http.Request, got map[string]any) *Page {
	n := Int(got, "pending")
	if n <= 0 {
		return &Page{Nodes: []*Node{}}
	}
	t := d.T(r)
	a := Warned("warning", FillText(t("duplicates_banner_text"+d.Suffix), "{count}", strconv.FormatInt(n, 10)))
	a.Children = append(a.Children, Btn(t("duplicates_title"), "soft", &Action{Do: Go, Href: d.Path + "/list"}))
	return &Page{Nodes: []*Node{a}}
}

func (d Duplicates) list(r *http.Request, got map[string]any) *Page {
	t := d.T(r)
	p := &Page{Title: t("duplicates_title")}
	suspects := d.List(t, got)
	if len(suspects) == 0 {
		p.Nodes = []*Node{Muted(t("no_results"))}
		return p
	}
	other := firstOf(d.Candidate, "duplicates_candidate")
	form := Post(d.Path+"/apply", "json")
	form.Confirm = t("duplicates_confirm_apply" + d.Suffix)
	for i, s := range suspects {
		at := "resolutions.n" + strconv.Itoa(i) + "."
		action := at + "action"
		find := d.Find
		target := &Node{T: Lookup, Name: at + d.Target + ":int?", Placeholder: t("duplicates_map_search_placeholder" + d.Suffix), Value: s.CandidateID,
			Options: []Option{{Value: s.CandidateID, Text: s.Candidate, On: true}}, Find: &find, When: &When{Field: action, Values: []string{"map"}}}
		card := Box(Hid(at+"flag_id:int", s.Flag), Txt(s.Name), Fact(t(other), s.Candidate+" #"+s.CandidateID))
		if s.Reason != "" {
			card.Children = append(card.Children, Fact(t("duplicates_reason"), s.Reason))
		}
		card.Children = append(card.Children,
			Pick(action, t("duplicates_action"), "map",
				Option{Value: "map", Text: t("duplicates_action_map")},
				Option{Value: "create_new", Text: t("duplicates_action_create_new" + d.Suffix)},
				Option{Value: "keep_as_is", Text: t("duplicates_action_keep_as_is")}),
			target,
			Btn(t("duplicates_compare"), "soft", &Action{Do: Go, Href: d.Path + "/detail?id=" + url.QueryEscape(s.Flag)}))
		form.Children = append(form.Children, card)
	}
	form.Children = append(form.Children, Sent(t("duplicates_apply")))
	p.Nodes = []*Node{Muted(t("duplicates_review_intro")), form}
	return p
}

func (d Duplicates) detail(r *http.Request, got map[string]any) *Page {
	t := d.T(r)
	flag, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil {
		return nil
	}
	p := &Page{Title: t("duplicates_compare")}
	decide := func(label, tone, action string, target int64) *Node {
		res := map[string]any{"flag_id": flag, "action": action}
		if target > 0 {
			res[d.Target] = target
		}
		return Btn(label, tone, &Action{Do: Call, Method: http.MethodPost, URL: d.Path + "/apply", Confirm: t("duplicates_confirm_apply" + d.Suffix), Body: map[string]any{"resolutions": []any{res}}})
	}
	var keep []*Node
	for _, side := range d.Sides(t, got) {
		card := Box(Head(3, side.Name))
		card.Children = append(card.Children, side.Nodes...)
		p.Nodes = append(p.Nodes, card)
		keep = append(keep, decide(FillText(t("duplicates_keep_button"), "{name}", side.Name), "", "map", side.ID))
	}
	p.Nodes = append(p.Nodes, Muted(t("duplicates_merge_explainer"+d.Suffix)), Row(keep...),
		decide(t("duplicates_action_create_new"+d.Suffix), "soft", "create_new", 0),
		Btn(t("duplicates_back"), "soft", &Action{Do: Go, Href: d.Path + "/list"}))
	return p
}

// FillText puts values in place of the marks of a text, given in pairs.
func FillText(s string, pairs ...string) string { return strings.NewReplacer(pairs...).Replace(s) }

// Joined is the parts that hold something with sep between them.
func Joined(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

// Asks is a field with its longest value and whether it has to be filled in.
func Asks(kind, name, label, value string, longest int, required bool) *Node {
	k := Fld(kind, name, label, value)
	k.MaxLen, k.Required = longest, required
	return k
}

// Cells is a table row of plain texts.
func Cells(texts ...string) TableRow {
	var row TableRow
	for _, s := range texts {
		row.Cells = append(row.Cells, []*Node{Txt(s)})
	}
	return row
}

// Refusal puts the code of a refused request in words, for RuleSet.Problem. It is
// "" when the answer has a text of its own.
func Refusal(t func(string) string, got map[string]any) string {
	if Str(got, "message") != "" {
		return ""
	}
	if detail := Str(got, "detail"); detail != "" {
		return detail
	}
	code := Str(got, "error")
	if code == "" {
		return t("system_error")
	}
	if strings.ContainsFunc(code, func(c rune) bool { return c != '_' && (c < 'a' || c > 'z') && (c < '0' || c > '9') }) {
		return ""
	}
	if s := t(code); s != code && s != "" {
		return s
	}
	return t("system_error")
}
