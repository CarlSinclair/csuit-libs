package account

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
	"github.com/CarlSinclair/csuit-libs/tenantself"
	"github.com/CarlSinclair/csuit-libs/twofa"
)

const loginConfirmPrefix = "lg:"

type Telegram struct {
	mu   sync.RWMutex
	bot  *telegram.Bot
	kits []*Kit
	// relays are services in other processes that share this bot, by the name
	// in their tokens. A bot has one webhook, so this process answers it and
	// passes on what is theirs.
	relays map[string]RelayFunc
}

// TelegramWebhookPath is where Telegram posts for a service that holds its own
// bot. Telegram sends no CSRF token, so that service's guard must exempt it.
const TelegramWebhookPath = "/telegram/webhook"

type RelayFunc func(ctx context.Context, q RelayRequest) (RelayAnswer, error)

// Relay passes the answers to tokens issued by the service called dir on to fn.
func (t *Telegram) Relay(dir string, fn RelayFunc) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.relays == nil {
		t.relays = map[string]RelayFunc{}
	}
	t.relays[dir] = fn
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
	if s.Token == "" || s.Username == "" {
		logger.Warn("account: Telegram sign-in and 2FA are off: the bot token and username are not both set")
		return
	}
	if s.APIBase == "" {
		logger.Error("account: Telegram sign-in and 2FA are off: the API base (proxy) is empty and the bot must go through the proxy")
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
	logger.Info("account: Telegram webhook registered at %s", webhookURL)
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
		logger.Warn("account: Telegram webhook refused loc=%s", logger.LocationFromRequest(r))
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var upd update
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&upd); err != nil {
		logger.Error("account: Telegram webhook update unreadable: %v", err)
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
		logger.Error("account: Telegram reply to chat %d failed: %v", chat, err)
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
			logger.Error("account: Telegram update handler panicked: %v", rec)
		}
	}()
	if cq := upd.CallbackQuery; cq != nil && cq.Message != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if err := bot.AnswerCallback(ctx, cq.ID); err != nil {
			logger.Warn("account: Telegram callback acknowledgement failed: %v", err)
		}
		cancel()
		if cq.Message.Chat.Type != "private" {
			return
		}
		q := RelayRequest{ChatID: cq.Message.Chat.ID, ChatType: cq.Message.Chat.Type, LangHint: cq.From.LanguageCode}
		switch {
		case strings.HasPrefix(cq.Data, twofa.CallbackPrefix):
			q.Action, q.Data = "twofa_answer", cq.Data
			dir, _ := twofa.CallbackTenant(cq.Data)
			t.reply(bot, q, t.route(dir, q))
		case strings.HasPrefix(cq.Data, loginConfirmPrefix):
			q.Action, q.Token = "login_confirm", strings.TrimPrefix(cq.Data, loginConfirmPrefix)
			dir, _ := telegram.ParseTelegramLoginToken(q.Token)
			t.reply(bot, q, t.route(dir, q))
		}
		return
	}
	m := upd.Message
	if m == nil || m.From == nil || m.From.IsBot {
		return
	}
	cmd, arg := telegram.ParseCommand(m.Text)
	cmd = strings.TrimPrefix(cmd, "/")
	q := RelayRequest{Action: cmd, Token: arg, ChatID: m.Chat.ID, ChatType: m.Chat.Type, LangHint: m.From.LanguageCode, Username: m.From.Username, FirstName: m.From.FirstName}
	switch cmd {
	case "stop":
		if m.Chat.Type == "private" {
			t.reply(bot, q, t.stopAll(q))
		}
	case "start":
		dir, named := telegram.TelegramTokenTenant(arg)
		if !named {
			t.send(bot, m.Chat.ID, t.text(tgLangOf(m.From.LanguageCode), "acct.tg_welcome"))
			return
		}
		ans := t.route(dir, q)
		if !ans.OK {
			ans = RelayAnswer{OK: true, Reply: t.text(tgLangOf(m.From.LanguageCode), "acct.tg_link_invalid")}
		}
		t.reply(bot, q, ans)
	}
}

// route answers in this process, or through the relay of the service that
// issued the token.
func (t *Telegram) route(dir string, q RelayRequest) RelayAnswer {
	t.mu.RLock()
	fn := t.relays[dir]
	t.mu.RUnlock()
	if fn == nil {
		return t.answer(q)
	}
	return t.callRelay(dir, fn, q)
}

func (t *Telegram) callRelay(dir string, fn RelayFunc, q RelayRequest) RelayAnswer {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ans, err := fn(ctx, q)
	if err != nil {
		logger.Error("account: Telegram relay of %q to %s for chat %d: %v", q.Action, dir, q.ChatID, err)
		return RelayAnswer{OK: true, Reply: t.text(tgLangOf(q.LangHint), "acct.tg_sys_err")}
	}
	return ans
}

// stopAll switches the alerts off in every service behind the bot, because the
// person sees one bot. A failure in any of them is what gets reported.
func (t *Telegram) stopAll(q RelayRequest) RelayAnswer {
	t.mu.RLock()
	relays := make(map[string]RelayFunc, len(t.relays))
	for dir, fn := range t.relays {
		relays[dir] = fn
	}
	t.mu.RUnlock()
	out := t.answer(q)
	failed := t.text(tgLangOf(q.LangHint), "acct.tg_sys_err")
	for dir, fn := range relays {
		if ans := t.callRelay(dir, fn, q); ans.OK && (!out.OK || ans.Reply == failed) {
			out = ans
		}
	}
	return out
}

func (t *Telegram) reply(bot *telegram.Bot, q RelayRequest, ans RelayAnswer) {
	if !ans.OK || ans.Reply == "" {
		logger.Warn("account: Telegram %q from chat %d was not claimed by any service", q.Action, q.ChatID)
		return
	}
	if ans.Confirm == "" {
		t.send(bot, q.ChatID, ans.Reply)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := bot.SendMessageButtons(ctx, strconv.FormatInt(q.ChatID, 10), ans.Reply, []telegram.Button{{Text: ans.ConfirmLabel, Data: loginConfirmPrefix + ans.Confirm}}); err != nil {
		logger.Error("account: Telegram sign-in prompt to chat %d failed: %v", q.ChatID, err)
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

func (k *Kit) tenantDir() string {
	if k.cfg.TelegramDir != "" {
		return k.cfg.TelegramDir
	}
	if d := strings.TrimSpace(tenantself.GetOwnDirName()); d != "" {
		return d
	}
	return k.cfg.Prefix
}

func (k *Kit) linkPrefix() string { return "link_" + k.tenantDir() + "_" }

func (k *Kit) tgLinkReply(token string, chat int64, chatType, lang string) (uid int64, linked bool, reply string) {
	if chatType != "private" || chat <= 0 {
		return 0, false, k.t(lang, "acct.tg_login_private_only")
	}
	uid, ok, err := k.consumeToken(token, purposeLink)
	if err != nil {
		logger.Error("%s auth: Telegram link: %v", k.cfg.Name, err)
		return 0, false, k.t(lang, "acct.tg_sys_err")
	}
	if !ok {
		return 0, false, k.t(lang, "acct.tg_link_invalid")
	}
	if err := k.setTelegramChat(uid, chat); err != nil {
		logger.Error("%s auth: Telegram link for %d: %v", k.cfg.Name, uid, err)
		return 0, false, k.t(lang, "acct.tg_sys_err")
	}
	k.audit(nil, uid, fmt.Sprintf("telegram_linked chat=%d", chat))
	return uid, true, k.t(lang, "acct.tg_linked")
}

func (k *Kit) initTelegram() {
	k.tgFlow = &telegram.LoginFlow{Kind: k.cfg.Prefix, LoginConfig: telegram.LoginConfig{
		OwnDirName: k.tenantDir,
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
			return telegram.LoginSubject{ID: a.ID, Disabled: !a.Active, Payload: a}, nil
		},
		LogSignIn: func(r *http.Request, sub telegram.LoginSubject) { k.audit(r, sub.ID, "telegram_login") },
		Finalize: func(w http.ResponseWriter, r *http.Request, sub telegram.LoginSubject) {
			a := sub.Payload.(row)
			next, err := k.SignIn(w, r, Subject{ID: a.ID, Email: a.Email}, twofa.ViaTelegram)
			if err != nil {
				logger.Error("%s auth: Telegram sign-in of %d: %v", k.cfg.Name, a.ID, err)
				writeJSON(w, http.StatusOK, map[string]any{"status": "rejected"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"status": "approved", "next": next})
		},
	}
}

func (k *Kit) tgLoginStart(w http.ResponseWriter, r *http.Request) {
	if !k.tg.Ready() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "telegram_off"})
		return
	}
	if !k.limits.Allow("tglogin:"+k.ip(r), 20, 10*time.Minute) {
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

const telegramPhotoPath = "/account/telegram/photo"

// telegramName is the @name of the linked account; the page is shown without it
// when Telegram does not answer.
func (k *Kit) telegramName(ctx context.Context, a row) string {
	bot := k.tg.Bot()
	if bot == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	name, err := k.tgPhotos.Username(ctx, bot, strconv.FormatInt(a.TG, 10))
	if err != nil {
		logger.Error("%s auth: Telegram name of account %d: %v", k.cfg.Name, a.ID, err)
	}
	return name
}

func (k *Kit) telegramPhoto(w http.ResponseWriter, r *http.Request, _ *Current, a row) {
	bot := k.tg.Bot()
	if bot == nil || a.TG <= 0 {
		http.NotFound(w, r)
		return
	}
	if err := k.tgPhotos.Serve(w, r, bot, strconv.FormatInt(a.TG, 10)); err != nil {
		logger.Error("%s auth: Telegram photo of account %d: %v", k.cfg.Name, a.ID, err)
	}
}
