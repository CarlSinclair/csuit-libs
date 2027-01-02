package account

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CarlSinclair/csuit-libs/telegram"
)

// A bot shared with another process: its answers go to the service whose name
// is in the token, and a relay that fails is reported to the person.
func TestSharedBotRoutesByToken(t *testing.T) {
	var sent []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read bot call: %v", err)
		}
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			sent = append(sent, string(raw))
		}
		if _, err := w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`)); err != nil {
			t.Errorf("answer bot call: %v", err)
		}
	}))
	defer api.Close()
	bot := telegram.New("1:x", "bot", "s")
	bot.API = api.URL
	var got []RelayRequest
	var fail error
	tg := &Telegram{}
	tg.Relay("cproof", func(_ context.Context, q RelayRequest) (RelayAnswer, error) {
		got = append(got, q)
		if q.Action == "start" && telegram.IsTelegramLoginToken(q.Token) {
			return RelayAnswer{OK: true, Reply: "sign in?", Confirm: q.Token, ConfirmLabel: "Yes"}, fail
		}
		return RelayAnswer{OK: true, Reply: "done"}, fail
	})
	run := func(raw string) {
		t.Helper()
		var u update
		if err := json.Unmarshal([]byte(raw), &u); err != nil {
			t.Fatal(err)
		}
		sent, got = nil, nil
		tg.process(bot, u)
		if len(sent) != 1 {
			t.Fatalf("%s: sent %v, want one message", raw, sent)
		}
	}
	msg := func(text string) string {
		return `{"message":{"text":"` + text + `","chat":{"id":7,"type":"private"},"from":{"first_name":"A","language_code":"en"}}}`
	}
	cb := func(data string) string {
		return `{"callback_query":{"id":"1","data":"` + data + `","from":{"language_code":"en"},"message":{"chat":{"id":7,"type":"private"}}}}`
	}
	login := "login_cproof_0123456789abcdef"
	link := "link_cproof_0123456789abcdef"
	for _, c := range []struct{ raw, action string }{
		{msg("/start " + login), "start"},
		{msg("/start " + link), "start"},
		{cb("lg:" + login), "login_confirm"},
		{cb("tg2fa:cproof:01234567890123456789:y"), "twofa_answer"},
		{msg("/stop"), "stop"},
	} {
		run(c.raw)
		if len(got) != 1 || got[0].Action != c.action || got[0].ChatID != 7 {
			t.Errorf("%s: relayed %+v", c.raw, got)
		}
	}
	run(msg("/start " + login))
	if !strings.Contains(sent[0], "lg:"+login) {
		t.Errorf("sign-in prompt has no confirm button: %s", sent[0])
	}
	run(msg("/start login_csuit-accounts_0123456789abcdef"))
	if len(got) != 0 {
		t.Errorf("a token of another service was relayed: %+v", got)
	}
	fail = errors.New("down")
	run(msg("/start " + link))
	if !strings.Contains(sent[0], "tg_sys_err") {
		t.Errorf("a failed relay was not reported: %v", sent)
	}
}
