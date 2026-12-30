package notifykit

import (
	"encoding/json"
	"html/template"
	"net/http"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// Account is the notification part of a product's account page: the matrix
// tab, the save handler and the bell. The product supplies only how to find
// the signed-in user, translate, read the CSRF token and report the result.
type Account struct {
	Name  string
	Store PrefStore
	// Items lists the in-app notifications for the bell; it defaults to
	// Store when that also implements Store.
	Items Store
	// Dispatcher sends the test notifications.
	Dispatcher *Dispatcher
	Events     func(r *http.Request, uid int64) []EventDef
	// SwitchChannels lists the channels that get a master switch; it defaults
	// to Channels.
	SwitchChannels func(uid int64) []string
	// LabelPrefix is the key prefix of category labels (default "notify.cat.").
	LabelPrefix string
	// Guard runs before a save. A non-empty key refuses the save and is
	// reported through Done; it may edit switches and prefs in place.
	Guard func(r *http.Request, uid int64, switches, prefs map[string]bool) (key string)
	// Tested runs after a test notification was sent.
	Tested func(r *http.Request, uid int64, channel string)
	// Saved runs after a successful save, for audit and confirmations.
	Saved func(r *http.Request, uid int64, switches, prefs map[string]bool)
	// Channels lists the channels this person can use, in order.
	Channels func(uid int64) []string
	T        func(r *http.Request, key string) string
	UserID   func(r *http.Request) (int64, bool)
	CSRF     func(r *http.Request) (name, value string)
	// Action is where the matrix form posts.
	Action string
	// ShowAdmin adds the staff events table for this person.
	ShowAdmin func(uid int64) bool
	// Hints adds a note under a channel (for example "link Telegram first").
	Hints func(r *http.Request, uid int64) map[string]string
	// Tools adds a control to a channel's row, see SettingsOptions.Tools.
	Tools func(r *http.Request, uid int64) map[string]template.HTML
	// Extra adds product-specific HTML below the form.
	Extra func(r *http.Request, uid int64) template.HTML
	// Done reports the outcome of a save: kind is "success" or "error".
	Done func(w http.ResponseWriter, r *http.Request, kind, key string)
	// BellPrefix and IconHref configure the bell.
	BellPrefix string
	IconHref   string
}

func (a *Account) Panel(r *http.Request, uid int64) template.HTML {
	values, err := a.Store.Prefs(uid)
	if err != nil {
		logger.Error("%s: load notification preferences for user %d: %v", a.Name, uid, err)
		values = map[string]bool{}
	}
	channels := a.Channels(uid)
	switches, err := a.Store.Channels(uid)
	if err != nil {
		logger.Error("%s: load notification channel switches for user %d: %v", a.Name, uid, err)
		switches = map[string]bool{}
	}
	var hints map[string]string
	if a.Hints != nil {
		hints = a.Hints(r, uid)
	}
	var tools map[string]template.HTML
	if a.Tools != nil {
		tools = a.Tools(r, uid)
	}
	var extra template.HTML
	if a.Extra != nil {
		extra = a.Extra(r, uid)
	}
	name, value := a.CSRF(r)
	return SettingsTab(SettingsOptions{
		Tools: tools,
		Extra: extra,
		Prefs: PrefsOptions{
			LabelPrefix: a.labelPrefix(),
			T:           func(key string) string { return a.T(r, key) },
			Action:      a.Action,
			Channels:    channels,
			Events:      a.Events(r, uid),
			Values:      values,
			Hints:       hints,
			CSRFName:    name,
			CSRFValue:   value,
		},
		Switches:     a.switches(uid),
		SwitchValues: switches,
		SwitchHints:  hints,
		TestAction:   a.testAction(),
		ShowAdmin:    a.ShowAdmin != nil && a.ShowAdmin(uid),
	})
}

func (a *Account) Save(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.UserID(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	channels := a.Channels(uid)
	prefs := ParsePrefs(r, a.Events(r, uid), channels)
	switches := ParseSwitches(r, a.switches(uid))
	if a.Guard != nil {
		if key := a.Guard(r, uid, switches, prefs); key != "" {
			a.Done(w, r, "error", key)
			return
		}
	}
	if err := a.Store.SetChannels(uid, switches); err != nil {
		logger.Error("%s: save notification channel switches for user %d: %v", a.Name, uid, err)
		a.Done(w, r, "error", "notifications_failed")
		return
	}
	if err := a.Store.SetPrefs(uid, prefs); err != nil {
		logger.Error("%s: save notification preferences for user %d: %v", a.Name, uid, err)
		a.Done(w, r, "error", "notifications_failed")
		return
	}
	if a.Saved != nil {
		a.Saved(r, uid, switches, prefs)
	}
	a.Done(w, r, "success", "notifications_saved")
}

// tested reports the outcome of a test: to the app, which asks from its own menu
// and shows the answer itself, or on the page.
func (a *Account) tested(w http.ResponseWriter, r *http.Request, kind, key string) {
	if !strings.Contains(r.Header.Get("Accept"), "application/json") {
		a.Done(w, r, kind, key)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{"ok": kind == "success"}); err != nil {
		logger.Warn("%s: answer of a test notification not written: %v", a.Name, err)
	}
}

// TestUnavailable answers a test when nothing can be sent at all.
func (a *Account) TestUnavailable(w http.ResponseWriter, r *http.Request) {
	a.tested(w, r, "error", "notifications_test_failed")
}

func (a *Account) Test(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.UserID(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	channel := r.PostFormValue("channel")
	valid := false
	for _, c := range a.Channels(uid) {
		valid = valid || c == channel
	}
	if !valid {
		logger.Warn("%s: test notification for user %d over unknown channel %q", a.Name, uid, channel)
		a.tested(w, r, "error", "notifications_test_failed")
		return
	}
	if err := a.Dispatcher.SendTest(r.Context(), uid, channel); err != nil {
		logger.Error("%s: test notification for user %d over %s failed: %v", a.Name, uid, channel, err)
		a.tested(w, r, "error", "notifications_test_failed")
		return
	}
	if a.Tested != nil {
		a.Tested(r, uid, channel)
	}
	a.tested(w, r, "success", "notifications_test_sent")
}

func (a *Account) Handler() *Handler {
	items := a.Items
	if items == nil {
		items, _ = a.Store.(Store)
	}
	return New(Config{Store: items, Prefix: "/notifications", Fallback: "/", UserID: a.UserID})
}

func (a *Account) Bell(r *http.Request) template.HTML {
	_, csrf := a.CSRF(r)
	return StandardBell(csrf, a.IconHref, a.labelPrefix(), func(key string) string { return a.T(r, key) })
}

// StandardBell renders the bell with the shared label keys (notify.bell.*)
// and the product's category labels under labelPrefix.
func StandardBell(csrf, iconHref, labelPrefix string, tr func(key string) string) template.HTML {
	cats := map[string]string{}
	for _, c := range Categories() {
		cats[c] = tr(labelPrefix + c)
	}
	return template.HTML(BellHTML("/notifications", csrf, iconHref, Labels{
		Title: tr("notify.bell.title"), Empty: tr("notify.bell.empty"), History: tr("notify.bell.history"),
		Back: tr("notify.bell.back"), MarkGroup: tr("notify.bell.mark_group"), Prev: tr("notify.bell.prev"),
		Next: tr("notify.bell.next"), Close: tr("notify.bell.close"), Error: tr("notify.bell.error"),
		Categories: cats,
	}))
}

func (a *Account) labelPrefix() string {
	if a.LabelPrefix == "" {
		return "notify.cat."
	}
	return a.LabelPrefix
}

func (a *Account) switches(uid int64) []string {
	if a.SwitchChannels != nil {
		return a.SwitchChannels(uid)
	}
	return a.Channels(uid)
}

func (a *Account) testAction() string {
	if a.Dispatcher == nil {
		return ""
	}
	return a.Action + "/test"
}
