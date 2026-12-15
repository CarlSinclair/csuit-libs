package account

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/notifykit"
)

const (
	EventSecurityPassword = "security.password"
	EventSecurityEmail    = "security.email"
	EventSecurity2FA      = "security.2fa"
	EventSecurityTelegram = "security.telegram"
	EventPlanLimit        = "system.plan_limit"
	EventPlanUsage        = "system.plan_usage"

	UsageAlertPercent = 80

	CategorySecurity = "security"
	CategorySystem   = "system"
)

func SecurityEvents() []notifykit.EventDef {
	on := []string{notifykit.ChanInApp, notifykit.ChanEmail, notifykit.ChanTelegram}
	locked := []string{notifykit.ChanEmail}
	return []notifykit.EventDef{
		{Name: EventSecurityPassword, Category: CategorySecurity, Defaults: on, Locked: locked},
		{Name: EventSecurityEmail, Category: CategorySecurity, Defaults: on, Locked: locked},
		{Name: EventSecurity2FA, Category: CategorySecurity, Defaults: on, Locked: locked},
		{Name: EventSecurityTelegram, Category: CategorySecurity, Defaults: on, Locked: locked},
	}
}

func PlanLimitEvent() notifykit.EventDef {
	return notifykit.EventDef{
		Name: EventPlanLimit, Category: CategorySystem, Audience: notifykit.AudienceAdmin,
		Defaults: []string{notifykit.ChanInApp, notifykit.ChanEmail, notifykit.ChanTelegram},
	}
}

func PlanUsageEvent() notifykit.EventDef {
	return notifykit.EventDef{
		Name: EventPlanUsage, Category: CategorySystem, Audience: notifykit.AudienceAdmin,
		Defaults: []string{notifykit.ChanInApp, notifykit.ChanEmail, notifykit.ChanTelegram},
	}
}

func UsageCrossed(used, limit int) bool {
	if limit <= 0 || used <= 0 {
		return false
	}
	return used*100 >= limit*UsageAlertPercent && (used-1)*100 < limit*UsageAlertPercent
}

func UsageData(what string, used, limit int) map[string]string {
	return map[string]string{"what": what, "used": strconv.Itoa(used), "max": strconv.Itoa(limit), "percent": strconv.Itoa(used * 100 / limit)}
}

func SecurityEventFor(action string) (string, bool) {
	switch {
	case action == "password_changed":
		return EventSecurityPassword, true
	case action == "email_changed":
		return EventSecurityEmail, true
	case action == "totp_enabled", action == "totp_disabled", action == "recovery_codes_regenerated":
		return EventSecurity2FA, true
	case action == "telegram_unlinked", strings.HasPrefix(action, "telegram_linked"):
		return EventSecurityTelegram, true
	}
	return "", false
}

func (k *Kit) RenderShared(lang, event string, data map[string]string) (title, body string, ok bool) {
	key := ""
	switch event {
	case EventSecurityPassword:
		key = "password"
	case EventSecurityEmail:
		key = "email"
	case EventSecurity2FA:
		key = "2fa"
	case EventSecurityTelegram:
		key = "telegram"
	case EventPlanLimit:
		return k.t(lang, "acct.notify_limit_title"), k.t(lang, "acct.notify_limit_body", "Max", data["max"], "What", k.limitNoun(lang, data["what"])), true
	case "test":
		return k.t(lang, "acct.notify_test_title"), k.t(lang, "acct.notify_test_body"), true
	case EventPlanUsage:
		return k.t(lang, "acct.notify_usage_title", "Percent", data["percent"]), k.t(lang, "acct.notify_usage_body", "Used", data["used"], "Max", data["max"], "What", k.limitNoun(lang, data["what"]), "Percent", data["percent"]), true
	default:
		return "", "", false
	}
	return k.t(lang, "acct.notify_security_"+key+"_title"), k.t(lang, "acct.notify_security_"+key+"_body"), true
}

func (k *Kit) limitNoun(lang, what string) string {
	key := "acct.limit_what_" + what
	if v := k.t(lang, key); v != "" && v != key {
		return v
	}
	return what
}

func (k *Kit) Recipient(ctx context.Context, id int64) (notifykit.Recipient, error) {
	a, err := k.row(id)
	if err != nil {
		return notifykit.Recipient{}, err
	}
	name := a.Email
	if i := strings.IndexByte(name, '@'); i > 0 {
		name = name[:i]
	}
	return notifykit.Recipient{UserID: a.ID, Name: name, Email: a.Email, Lang: a.Lang, TelegramChatID: a.TG}, nil
}

func (t *Telegram) SendText(ctx context.Context, chat int64, text string) error {
	bot := t.Bot()
	if bot == nil {
		return fmt.Errorf("telegram bot is not configured, message to chat %d not sent", chat)
	}
	return bot.SendMessage(ctx, fmt.Sprint(chat), text)
}

func (k *Kit) tgStop(chat int64, langHint string) (owned bool, reply string) {
	if chat <= 0 {
		return false, ""
	}
	lang := tgLangOf(langHint)
	rows, err := k.db.Query(`SELECT id FROM users WHERE telegram_chat_id=? AND active=1`, chat)
	if err != nil {
		logger.Error("%s auth: Telegram /stop lookup for chat %d: %v", k.cfg.Name, chat, err)
		return true, k.t(lang, "acct.tg_sys_err")
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			logger.Error("%s auth: Telegram /stop scan for chat %d: %v", k.cfg.Name, chat, err)
			return true, k.t(lang, "acct.tg_sys_err")
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		logger.Error("%s auth: Telegram /stop rows for chat %d: %v", k.cfg.Name, chat, err)
		return true, k.t(lang, "acct.tg_sys_err")
	}
	if len(ids) == 0 {
		return false, ""
	}
	if k.cfg.NotifyPrefs != nil {
		for _, id := range ids {
			if err := k.cfg.NotifyPrefs.SetChannels(id, map[string]bool{notifykit.ChanTelegram: false}); err != nil {
				logger.Error("%s auth: Telegram /stop could not switch alerts off for user %d chat %d: %v", k.cfg.Name, id, chat, err)
				return true, k.t(lang, "acct.tg_sys_err")
			}
			k.audit(nil, id, fmt.Sprintf("telegram_alerts_off chat=%d", chat))
		}
	}
	return true, k.t(lang, "acct.tg_alerts_off")
}
