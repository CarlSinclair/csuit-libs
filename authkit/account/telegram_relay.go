package account

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/telegram"
	"github.com/CarlSinclair/csuit-libs/twofa"
)

type relayRequest struct {
	Action   string `json:"action"`
	Token    string `json:"token"`
	Data     string `json:"data"`
	ChatID   int64  `json:"chat_id"`
	ChatType string `json:"chat_type"`
	LangHint string `json:"lang_hint"`
	Username string `json:"username"`
}

type relayAnswer struct {
	LinkedUserID int64  `json:"linked_user_id,omitempty"`
	OK           bool   `json:"ok"`
	Reply        string `json:"reply"`
	Confirm      string `json:"confirm"`
	ConfirmLabel string `json:"confirm_label"`
}

func relayWrite(w http.ResponseWriter, status int, a relayAnswer) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(a); err != nil {
		logger.Error("account: Telegram relay answer not written: %v", err)
	}
}

func relaySecretOK(r *http.Request) bool {
	want := strings.TrimSpace(os.Getenv("INTERNAL_API_SECRET"))
	given := strings.TrimSpace(r.Header.Get("X-Internal-Secret"))
	return want != "" && given != "" && subtle.ConstantTimeCompare([]byte(given), []byte(want)) == 1
}

func (t *Telegram) HandleRelay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		relayWrite(w, http.StatusMethodNotAllowed, relayAnswer{})
		return
	}
	if !relaySecretOK(r) {
		logger.Warn("account: Telegram relay refused, bad or missing internal secret loc=%s", logger.LocationFromRequest(r))
		relayWrite(w, http.StatusUnauthorized, relayAnswer{})
		return
	}
	var req relayRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		logger.Error("account: Telegram relay body unreadable: %v", err)
		relayWrite(w, http.StatusBadRequest, relayAnswer{})
		return
	}
	if !t.Ready() {
		logger.Error("account: Telegram relay for action %q received but the bot is not configured on this tenant", req.Action)
		relayWrite(w, http.StatusOK, relayAnswer{})
		return
	}
	t.mu.RLock()
	kits := append([]*Kit(nil), t.kits...)
	t.mu.RUnlock()
	lang := tgLangOf(req.LangHint)
	token := strings.TrimSpace(req.Token)
	switch {
	case req.Action == "start" && telegram.IsTelegramLoginToken(token):
		who := telegram.LoginIdentity{Username: req.Username, Lang: req.LangHint}
		for _, k := range kits {
			if owned, reply, confirm, label := k.tgFlow.ProcessTelegramLoginStartAs(token, req.ChatID, req.ChatType, req.LangHint, who); owned {
				relayWrite(w, http.StatusOK, relayAnswer{OK: true, Reply: reply, Confirm: confirm, ConfirmLabel: label})
				return
			}
		}
	case req.Action == "start" && strings.HasPrefix(token, "link_"):
		for _, k := range kits {
			if strings.HasPrefix(token, k.linkPrefix()) {
				uid, linked, reply := k.tgLinkReply(token, req.ChatID, req.ChatType, lang)
				ans := relayAnswer{OK: true, Reply: reply}
				if linked {
					ans.LinkedUserID = uid
				}
				relayWrite(w, http.StatusOK, ans)
				return
			}
		}
	case req.Action == "login_confirm":
		for _, k := range kits {
			if owned, reply := k.tgFlow.ProcessTelegramLoginConfirm(token, req.ChatID, req.LangHint); owned {
				relayWrite(w, http.StatusOK, relayAnswer{OK: true, Reply: reply})
				return
			}
		}
	case req.Action == "stop":
		for _, k := range kits {
			if owned, reply := k.tgStop(req.ChatID, req.LangHint); owned {
				relayWrite(w, http.StatusOK, relayAnswer{OK: true, Reply: reply})
				return
			}
		}
		relayWrite(w, http.StatusOK, relayAnswer{})
		return
	case req.Action == "avatar":
		relayWrite(w, http.StatusOK, relayAnswer{OK: true})
		return
	case req.Action == "twofa_answer":
		_, approved, accepted := twofa.HandleCallback(req.Data, req.ChatID)
		key := "acct.tg_2fa_stale"
		if accepted && approved {
			key = "acct.tg_2fa_approved"
		} else if accepted {
			key = "acct.tg_2fa_denied"
		}
		relayWrite(w, http.StatusOK, relayAnswer{OK: true, Reply: t.text(lang, key)})
		return
	}
	logger.Warn("account: Telegram relay action %q not handled chat=%d", req.Action, req.ChatID)
	relayWrite(w, http.StatusOK, relayAnswer{})
}
