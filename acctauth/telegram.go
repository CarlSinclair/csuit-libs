package acctauth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/telegram"
	"github.com/CarlSinclair/csuit-libs/twofa"
)

const loginConfirmPrefix = "lg:"

type Telegram struct {
	mu   sync.RWMutex
	bot  *telegram.Bot
	kits []*Kit
}

var TG = &Telegram{}

func (t *Telegram) Ready() bool {
	if t == nil {
		return false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.bot != nil
}

func (t *Telegram) Bot() *telegram.Bot {
	if t == nil {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.bot
}

func (t *Telegram) attach(k *Kit) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.kits = append(t.kits, k)
}

type TelegramSettings struct{ Token, Username, WebhookSecret, APIBase string }

func (t *Telegram) Configure(s TelegramSettings) {
	if s.Token == "" || s.Username == "" || s.WebhookSecret == "" {
		logger.Warn("acctauth: Telegram sign-in and 2FA are off: the bot token, username and webhook secret are not all set")
		return
	}
	if s.APIBase == "" {
		logger.Error("acctauth: Telegram sign-in and 2FA are off: the API base (proxy) is empty and the bot must go through the proxy")
		return
	}
	bot := telegram.New(s.Token, s.Username, s.WebhookSecret)
	bot.API = s.APIBase
	t.mu.Lock()
	t.bot = bot
	t.mu.Unlock()
}

func (t *Telegram) Register(ctx context.Context, webhookURL string) error {
	bot := t.Bot()
	if bot == nil {
		return nil
	}
	if err := bot.SetWebhook(ctx, webhookURL); err != nil {
		return fmt.Errorf("register Telegram webhook %s: %w", webhookURL, err)
	}
	logger.Info("acctauth: Telegram webhook registered at %s", webhookURL)
	return nil
}

type update struct {
	Message *struct {
		Text string `json:"text"`
		Chat struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
		From *struct {
			Username     string `json:"username"`
			FirstName    string `json:"first_name"`
			IsBot        bool   `json:"is_bot"`
			LanguageCode string `json:"language_code"`
		} `json:"from"`
	} `json:"message"`
	CallbackQuery *struct {
		ID   string `json:"id"`
		Data string `json:"data"`
		From struct {
			LanguageCode string `json:"language_code"`
		} `json:"from"`
		Message *struct {
			Chat struct {
				ID   int64  `json:"id"`
				Type string `json:"type"`
			} `json:"chat"`
		} `json:"message"`
	} `json:"callback_query"`
}

func (t *Telegram) Webhook(w http.ResponseWriter, r *http.Request) {
	bot := t.Bot()
	if bot == nil || !bot.VerifyWebhook(r) {
		logger.Warn("acctauth: Telegram webhook refused loc=%s", logger.LocationFromRequest(r))
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var upd update
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&upd); err != nil {
		logger.Error("acctauth: Telegram webhook update unreadable: %v", err)
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusOK)
	go t.process(bot, upd)
}

func (t *Telegram) send(bot *telegram.Bot, chat int64, text string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := bot.SendMessage(ctx, strconv.FormatInt(chat, 10), text); err != nil {
		logger.Error("acctauth: Telegram reply to chat %d failed: %v", chat, err)
	}
}

func (t *Telegram) text(lang, key string) string {
	t.mu.RLock()
	kits := t.kits
	t.mu.RUnlock()
	if len(kits) == 0 {
		return key
	}
	return kits[0].t(lang, key)
}

func (t *Telegram) process(bot *telegram.Bot, upd update) {
	defer func() {
		if rec := recover(); rec != nil {
			logger.Error("acctauth: Telegram update handler panicked: %v", rec)
		}
	}()
	t.mu.RLock()
	kits := append([]*Kit(nil), t.kits...)
	t.mu.RUnlock()
	if cq := upd.CallbackQuery; cq != nil && cq.Message != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if err := bot.AnswerCallback(ctx, cq.ID); err != nil {
			logger.Warn("acctauth: Telegram callback acknowledgement failed: %v", err)
		}
		cancel()
		chat, lang := cq.Message.Chat.ID, cq.From.LanguageCode
		if cq.Message.Chat.Type != "private" {
			return
		}
		switch {
		case strings.HasPrefix(cq.Data, twofa.CallbackPrefix):
			if _, approved, accepted := twofa.HandleCallback(cq.Data, chat); accepted {
				logger.Info("acctauth: Telegram 2FA answer recorded chat=%d approved=%v", chat, approved)
			}
		case strings.HasPrefix(cq.Data, loginConfirmPrefix):
			for _, k := range kits {
				if owned, reply := k.tgFlow.ProcessTelegramLoginConfirm(strings.TrimPrefix(cq.Data, loginConfirmPrefix), chat, lang); owned {
					if reply != "" {
						t.send(bot, chat, reply)
					}
					return
				}
			}
		}
		return
	}
	m := upd.Message
	if m == nil || m.From == nil || m.From.IsBot {
		return
	}
	cmd, arg := telegram.ParseCommand(m.Text)
	if cmd != "start" {
		return
	}
	arg = strings.TrimSpace(arg)
	lang := tgLangOf(m.From.LanguageCode)
	switch {
	case telegram.IsTelegramLoginToken(arg):
		who := telegram.LoginIdentity{Username: m.From.Username, FirstName: m.From.FirstName, Lang: m.From.LanguageCode}
		for _, k := range kits {
			owned, reply, confirm, label := k.tgFlow.ProcessTelegramLoginStartAs(arg, m.Chat.ID, m.Chat.Type, m.From.LanguageCode, who)
			if !owned {
				continue
			}
			if confirm == "" {
				t.send(bot, m.Chat.ID, reply)
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			if _, err := bot.SendMessageButtons(ctx, strconv.FormatInt(m.Chat.ID, 10), reply, []telegram.Button{{Text: label, Data: loginConfirmPrefix + confirm}}); err != nil {
				logger.Error("acctauth: Telegram sign-in prompt to chat %d failed: %v", m.Chat.ID, err)
			}
			cancel()
			return
		}
	case strings.Contains(arg, "_link_"):
		for _, k := range kits {
			if strings.HasPrefix(arg, k.linkPrefix()) {
				k.tgLink(bot, t, arg, m.Chat.ID, m.Chat.Type, lang)
				return
			}
		}
	default:
		t.send(bot, m.Chat.ID, t.text(lang, "acct.tg_welcome"))
	}
}

func tgLangOf(hint string) string {
	hint = strings.ToLower(strings.TrimSpace(hint))
	if i := strings.IndexAny(hint, "-_"); i > 0 {
		hint = hint[:i]
	}
	if hint == "" {
		return "en"
	}
	return hint
}

func (k *Kit) linkPrefix() string { return "link_" + k.cfg.Prefix + "_" }

func (k *Kit) tgLink(bot *telegram.Bot, t *Telegram, token string, chat int64, chatType, lang string) {
	if chatType != "private" || chat <= 0 {
		t.send(bot, chat, k.t(lang, "acct.tg_login_private_only"))
		return
	}
	uid, ok, err := k.consumeToken(token, purposeLink)
	if err != nil {
		logger.Error("%s auth: Telegram link: %v", k.cfg.Name, err)
		t.send(bot, chat, k.t(lang, "acct.tg_sys_err"))
		return
	}
	if !ok {
		t.send(bot, chat, k.t(lang, "acct.tg_link_invalid"))
		return
	}
	if err := k.setTelegramChat(uid, chat); err != nil {
		logger.Error("%s auth: Telegram link for %d: %v", k.cfg.Name, uid, err)
		t.send(bot, chat, k.t(lang, "acct.tg_sys_err"))
		return
	}
	k.audit(nil, uid, fmt.Sprintf("telegram_linked chat=%d", chat))
	t.send(bot, chat, k.t(lang, "acct.tg_linked"))
}

func (k *Kit) initTelegram() {
	k.tgFlow = &telegram.LoginFlow{Kind: k.cfg.Prefix, LoginConfig: telegram.LoginConfig{
		OwnDirName: func() string { return k.cfg.Prefix },
		FindUsers: func(chat int64) ([]int64, error) {
			rows, err := k.db.Query(`SELECT id FROM users WHERE telegram_chat_id=? AND active=1`, chat)
			if err != nil {
				return nil, fmt.Errorf("%s telegram users for chat %d: %w", k.cfg.Name, chat, err)
			}
			defer rows.Close()
			var ids []int64
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					return nil, fmt.Errorf("%s scan telegram user: %w", k.cfg.Name, err)
				}
				ids = append(ids, id)
			}
			if err := rows.Err(); err != nil {
				return nil, err
			}
			if len(ids) == 0 && k.cfg.TelegramSignup != nil {
				id, err := k.cfg.TelegramSignup(chat)
				if err != nil {
					return nil, fmt.Errorf("%s telegram sign-up for chat %d: %w", k.cfg.Name, chat, err)
				}
				ids = append(ids, id)
			}
			return ids, nil
		},
		Text: func(langHint, key string) string {
			return k.t(tgLangOf(langHint), "acct.tg_"+strings.TrimPrefix(key, "tg_"))
		},
	}}
	k.tgHTTP = telegram.LoginHTTPConfig{
		Flow: k.tgFlow,
		BotUsername: func() string {
			if b := k.tg.Bot(); b != nil {
				return b.Username
			}
			return ""
		},
		Where: k.ip,
		LookupUser: func(id int64) (telegram.LoginSubject, error) {
			a, err := k.row(id)
			if err != nil {
				return telegram.LoginSubject{}, err
			}
			p := k.prefs.Get(id)
			enabled := p.Enabled(a.TOTPOn, k.telegramLinked(a))
			return telegram.LoginSubject{ID: a.ID, Disabled: !a.Active, TwoFA: p.NeedsStep(twofa.ViaTelegram, enabled), Payload: a}, nil
		},
		LogSignIn: func(r *http.Request, sub telegram.LoginSubject) { k.audit(r, sub.ID, "telegram_login") },
		Temp2FAToken: func(id int64) (string, error) {
			temp, err := k.flow.GenerateTemp2FAToken(id)
			if err != nil {
				return "", err
			}
			if err := twofa.MarkDone(temp, twofa.MethodTelegram); err != nil {
				return "", err
			}
			return temp, nil
		},
		Finalize: func(w http.ResponseWriter, r *http.Request, sub telegram.LoginSubject) {
			a := sub.Payload.(row)
			if err := k.Issue(w, r, Subject{ID: a.ID, Email: a.Email}); err != nil {
				logger.Error("%s auth: Telegram sign-in could not issue a session for %d: %v", k.cfg.Name, a.ID, err)
				writeJSON(w, http.StatusOK, map[string]any{"status": "rejected"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"status": "approved", "next": k.cfg.Home})
		},
		TwoFAPath: "/auth/2fa",
	}
}

func (k *Kit) tgLoginStart(w http.ResponseWriter, r *http.Request) {
	if !k.tg.Ready() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "telegram_off"})
		return
	}
	if !k.limits.allow("tglogin:"+k.ip(r), 20, 10*time.Minute) {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "too_many"})
		return
	}
	k.tgHTTP.HandleStart(w, r)
}

func (k *Kit) tgLoginPoll(w http.ResponseWriter, r *http.Request) {
	if !k.tg.Ready() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "telegram_off"})
		return
	}
	k.tgHTTP.HandlePoll(w, r)
}
