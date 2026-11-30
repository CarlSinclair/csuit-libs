package tourkit

import (
	"encoding/json"
	"html/template"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const (
	OverviewBit = 0
	MaxBits     = 40
	AllBits     = int64(1)<<MaxBits - 1
)

func BitMask(bit int) int64 {
	if bit < 0 || bit >= MaxBits {
		return 0
	}
	return int64(1) << uint(bit)
}

func Pending(mask int64, bit int) bool {
	return mask&BitMask(bit) != 0
}

func ValidBit(bit int) bool {
	return bit >= 0 && bit < MaxBits
}

type StepDef struct {
	Nav     string
	Sel     string
	Fixture string
	Key     string
	Term    bool
}

type Page struct {
	Bit   int
	Steps []StepDef
}

type Step struct {
	Nav      string `json:"nav,omitempty"`
	Sel      string `json:"sel,omitempty"`
	Fixture  string `json:"fixture,omitempty"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Term     string `json:"term,omitempty"`
	TermBody string `json:"termBody,omitempty"`
}

type Tour struct {
	Bit   int    `json:"bit"`
	Kind  string `json:"kind"`
	Steps []Step `json:"steps"`
}

type Labels struct {
	Next     string `json:"next"`
	Back     string `json:"back"`
	Skip     string `json:"skip"`
	Done     string `json:"done"`
	Progress string `json:"progress"`
}

type Config struct {
	Endpoint string `json:"endpoint"`
	Labels   Labels `json:"labels"`
	Queue    []Tour `json:"queue"`
}

type Options struct {
	Mask     int64
	Endpoint string
	T        func(string) string
	Overview []StepDef
	Page     *Page
}

func resolve(t func(string) string, defs []StepDef) []Step {
	out := make([]Step, 0, len(defs))
	for _, d := range defs {
		s := Step{
			Nav:     d.Nav,
			Sel:     d.Sel,
			Fixture: d.Fixture,
			Title:   t("tour_" + d.Key + "_title"),
			Body:    t("tour_" + d.Key + "_body"),
		}
		if d.Term {
			s.Term = t("tour_" + d.Key + "_term")
			s.TermBody = t("tour_" + d.Key + "_term_body")
		}
		out = append(out, s)
	}
	return out
}

func PageBit(p *Page) (int, bool) {
	if p == nil {
		return 0, false
	}
	return p.Bit, true
}

func (o Options) JSON() template.JS {
	if o.Mask == 0 || o.T == nil {
		return ""
	}
	var queue []Tour
	if Pending(o.Mask, OverviewBit) && len(o.Overview) > 0 {
		queue = append(queue, Tour{Bit: OverviewBit, Kind: "overview", Steps: resolve(o.T, o.Overview)})
	}
	if o.Page != nil && Pending(o.Mask, o.Page.Bit) && len(o.Page.Steps) > 0 {
		queue = append(queue, Tour{Bit: o.Page.Bit, Kind: "page", Steps: resolve(o.T, o.Page.Steps)})
	}
	if len(queue) == 0 {
		return ""
	}
	cfg := Config{
		Endpoint: o.Endpoint,
		Labels: Labels{
			Next:     o.T("tour_next"),
			Back:     o.T("tour_back"),
			Skip:     o.T("tour_skip"),
			Done:     o.T("tour_done"),
			Progress: o.T("tour_progress"),
		},
		Queue: queue,
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		logger.Error("tourkit: marshal tour data failed: %v", err)
		return ""
	}
	return template.JS(b)
}

func ApplyToggle(current int64, enabled bool) int64 {
	if !enabled {
		return 0
	}
	if current != 0 {
		return current
	}
	return AllBits
}
