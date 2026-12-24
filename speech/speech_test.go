package speech

import (
	"strings"
	"testing"
)

func TestParseAnswerAndCaptions(t *testing.T) {
	segs, err := parseAnswer(200, []byte(`{"success":true,"result":{"text":"a","segments":[{"start":0,"end":4.7,"text":" No  módulo 4 "},{"start":3661.5,"end":3662,"text":"a --> b"},{"start":5,"end":5,"text":"x"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := "WEBVTT\n\n00:00:00.000 --> 00:00:04.700\nNo módulo 4\n\n01:01:01.500 --> 01:01:02.000\na -> b\n\n"
	if got := string(webVTT(segs)); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestParseAnswerRefusals(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
	}{{429, `{"success":false}`}, {200, `{"success":false}`}, {200, `x`}, {200, `{"success":true,"result":{"text":"hi"}}`}} {
		if _, err := parseAnswer(c.status, []byte(c.body)); err == nil {
			t.Errorf("status %d body %s: accepted", c.status, c.body)
		}
	}
	if segs, err := parseAnswer(200, []byte(`{"success":true,"result":{"text":""}}`)); err != nil || !strings.HasPrefix(string(webVTT(segs)), "WEBVTT") {
		t.Errorf("silent audio refused: %v", err)
	}
}

func TestPassesFreeAlertsOnce(t *testing.T) {
	for _, c := range []struct {
		used  int64
		added int
		want  bool
	}{{FreeMinutes, 10, false}, {FreeMinutes + 1, 1, true}, {FreeMinutes + 300, 400, true}, {FreeMinutes + 11, 10, false}} {
		if got := passesFree(c.used, c.added); got != c.want {
			t.Errorf("used %d added %d: got %v", c.used, c.added, got)
		}
	}
}
