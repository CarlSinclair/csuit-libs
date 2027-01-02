package account

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/CarlSinclair/csuit-libs/httpkit"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/telegram"
	"github.com/CarlSinclair/csuit-libs/twofa"
)

// RelayRequest is one answer from Telegram, passed to the service it is for.
type RelayRequest struct {
	Action    string `json:"action"`
	Token     string `json:"token"`
	Data      string `json:"data"`
	ChatID    int64  `json:"chat_id"`
	ChatType  string `json:"chat_type"`
	LangHint  string `json:"lang_hint"`
	Username  string `json:"username"`
	FirstName string `json:"first_name,omitempty"`
}

type RelayAnswer struct {
	LinkedUserID int64  `json:"linked_user_id,omitempty"`
	OK           bool   `json:"ok"`
	Reply        string `json:"reply"`
	Confirm      string `json:"confirm"`
	ConfirmLabel string `json:"confirm_label"`
}

func relayWrite(w http.ResponseWriter, status int, a RelayAnswer) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(a); err != nil {
		logger.Error("account: Telegram relay answer not written: %v", err)
	}
}

func (t *Telegram) HandleRelay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		relayWrite(w, http.StatusMethodNotAllowed, RelayAnswer{})
		return
	}
	if !httpkit.InternalSecretOK(r) {
		logger.Warn("account: Telegram relay refused, bad or missing internal secret loc=%s", logger.LocationFromRequest(r))
		relayWrite(w, http.StatusUnauthorized, RelayAnswer{})
		return
	}
	t.HandleTrustedRelay(w, r)
}

// HandleTrustedRelay is HandleRelay for a listener that has already checked who
// is calling, such as a unix socket that verifies the peer's user.
func (t *Telegram) HandleTrustedRelay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		relayWrite(w, http.StatusMethodNotAllowed, RelayAnswer{})
		return
	}
	var q RelayRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q); err != nil {
		logger.Error("account: Telegram relay body unreadable: %v", err)
		relayWrite(w, http.StatusBadRequest, RelayAnswer{})
		return
	}
	if !t.Ready() {
		logger.Error("account: Telegram relay for action %q received but the bot is not configured on this tenant", q.Action)
		relayWrite(w, http.StatusOK, RelayAnswer{})
		return
	}
	relayWrite(w, http.StatusOK, t.answer(q))
}

// answer handles q with the accounts of this process.
func (t *Telegram) answer(q RelayRequest) RelayAnswer {
	t.mu.RLock()
	kits := append([]*Kit(nil), t.kits...)
	t.mu.RUnlock()
	lang := tgLangOf(q.LangHint)
	token := strings.TrimSpace(q.Token)
	switch {
	case q.Action == "start" && telegram.IsTelegramLoginToken(token):
		who := telegram.LoginIdentity{Username: q.Username, FirstName: q.FirstName, Lang: q.LangHint}
		for _, k := range kits {
			if owned, reply, confirm, label := k.tgFlow.ProcessTelegramLoginStartAs(token, q.ChatID, q.ChatType, q.LangHint, who); owned {
				return RelayAnswer{OK: true, Reply: reply, Confirm: confirm, ConfirmLabel: label}
			}
		}
	case q.Action == "start" && strings.HasPrefix(token, telegram.TelegramLinkPrefix):
		for _, k := range kits {
			if strings.HasPrefix(token, k.linkPrefix()) {
				uid, linked, reply := k.tgLinkReply(token, q.ChatID, q.ChatType, lang)
				ans := RelayAnswer{OK: true, Reply: reply}
				if linked {
					ans.LinkedUserID = uid
				}
				return ans
			}
		}
	case q.Action == "login_confirm":
		for _, k := range kits {
			if owned, reply := k.tgFlow.ProcessTelegramLoginConfirm(token, q.ChatID, q.LangHint); owned {
				return RelayAnswer{OK: true, Reply: reply}
			}
		}
	case q.Action == "stop":
		var out RelayAnswer
		failed := t.text(lang, "acct.tg_sys_err")
		for _, k := range kits {
			if owned, reply := k.tgStop(q.ChatID, q.LangHint); owned && (!out.OK || reply == failed) {
				out = RelayAnswer{OK: true, Reply: reply}
			}
		}
		return out
	case q.Action == "avatar":
		return RelayAnswer{OK: true}
	case q.Action == "twofa_answer":
		_, approved, accepted := twofa.HandleCallback(q.Data, q.ChatID)
		key := "acct.tg_2fa_stale"
		if accepted && approved {
			key = "acct.tg_2fa_approved"
		} else if accepted {
			key = "acct.tg_2fa_denied"
		}
		return RelayAnswer{OK: true, Reply: t.text(lang, key)}
	}
	logger.Warn("account: Telegram relay action %q not handled chat=%d", q.Action, q.ChatID)
	return RelayAnswer{}
}
