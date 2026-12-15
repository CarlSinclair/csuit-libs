package notifykit

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// Delivery channels. In-app is the bell; push is Web Push to the browser.
const (
	ChanInApp    = "inapp"
	ChanEmail    = "email"
	ChanTelegram = "telegram"
	ChanPush     = "push"
)

// AllChannels is the order channels are tried and listed in.
var AllChannels = []string{ChanInApp, ChanEmail, ChanTelegram, ChanPush}

// EventDef declares one notification a product can send.
type EventDef struct {
	Name     string
	Category string
	// Defaults are the channels on until the person chooses otherwise.
	Defaults []string
	// Locked channels cannot be turned off (security events by email).
	Locked []string
	// Audience is "" for events a member receives, AudienceAdmin for events
	// only a staff member receives. The settings tab lists them separately.
	Audience string
	// Key gives the event its own switch instead of sharing its category's
	// (a product can list each admin alert on its own). Label is the locale key of
	// that switch's row.
	Key   string
	Label string
	// Hidden events are sent but never listed on the settings tab.
	Hidden bool
	// Only limits the event to these channels; empty means every channel.
	Only []string
}

const AudienceAdmin = "admin"

// PrefCategory is the key under which an event's choices are stored. Admin
// events never share a switch with the member event of the same category.
func (e EventDef) PrefCategory() string {
	base := e.Category
	if e.Key != "" {
		base = e.Key
	}
	if e.Audience == AudienceAdmin {
		return AudienceAdmin + ":" + base
	}
	return base
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Recipient is who a notification goes to.
type Recipient struct {
	UserID         int64
	Name           string
	Email          string
	Lang           string
	TelegramChatID int64
}

// Rendered is a notification in the recipient's language.
type Rendered struct {
	Title string
	Body  string
	Link  string
	// Data is what the caller passed to Notify, handed on to the senders.
	Data map[string]string
	// UserID is the recipient, for senders that log or look things up.
	UserID int64
}

// Hooks are the product's side: who the person is, their wording, and the
// actual senders. A nil sender means the product has no such channel.
type Hooks struct {
	Directory func(ctx context.Context, userID int64) (Recipient, error)
	Render    func(ctx context.Context, rcpt Recipient, event string, data map[string]string) (Rendered, error)
	Email     func(ctx context.Context, rcpt Recipient, event string, m Rendered) error
	Telegram  func(ctx context.Context, chatID int64, m Rendered) error
	Push      func(ctx context.Context, userID int64, m Rendered, unread int64) error
	// Admins lists the user ids that receive admin-facing events.
	Admins func(ctx context.Context) ([]int64, error)
	// TenantChats lists the shared chats an owner chose for admin alerts. When
	// it returns any, NotifyAdmins sends the Telegram copy of an admin event to
	// each of them once; when it returns none each admin's own linked chat is
	// used.
	TenantChats func(ctx context.Context) ([]int64, error)
	// TenantChatsAlso keeps each admin's own Telegram copy as well as the
	// shared chats. By default the shared chats replace it.
	TenantChatsAlso bool
	// TestCategory is the category of the in-app test notification; empty
	// means CatOther.
	TestCategory string
}

// DispatchStore is what the dispatcher needs from storage. SQLStore
// implements it; a product with its own tables can adapt them.
type DispatchStore interface {
	PrefStore
	Add(userID int64, it Item) error
	Unread(userID int64) (int64, error)
}

// OnceStore adds the once-only markers NotifyOnce needs. A store without it
// makes NotifyOnce report an error instead of sending twice.
type OnceStore interface {
	Once(userID int64, event, key string) (bool, error)
	Forget(userID int64, event, key string) error
}

// PrefStore holds a person's choices: one switch per channel overall and one
// per (PrefCategory, channel).
type PrefStore interface {
	Pref(userID int64, category, channel string) (enabled, set bool, err error)
	Prefs(userID int64) (map[string]bool, error)
	SetPrefs(userID int64, values map[string]bool) error
	Channel(userID int64, channel string) (enabled, set bool, err error)
	Channels(userID int64) (map[string]bool, error)
	SetChannels(userID int64, values map[string]bool) error
}

var (
	_ DispatchStore = (*SQLStore)(nil)
	_ OnceStore     = (*SQLStore)(nil)
)

// Dispatcher sends an event to a person on every channel they allow.
type Dispatcher struct {
	events map[string]EventDef
	store  DispatchStore
	h      Hooks
}

func NewDispatcher(events []EventDef, store DispatchStore, h Hooks) (*Dispatcher, error) {
	if store == nil || h.Directory == nil || h.Render == nil {
		return nil, errors.New("notifykit: store, Directory and Render are required")
	}
	m := make(map[string]EventDef, len(events))
	for _, e := range events {
		if e.Name == "" {
			return nil, errors.New("notifykit: event without a name")
		}
		e.Category = NormalizeCategory(e.Category)
		m[e.Name] = e
	}
	return &Dispatcher{events: m, store: store, h: h}, nil
}

// Events returns the declared events in category order, for the preferences
// panel.
func (d *Dispatcher) Events() []EventDef {
	out := make([]EventDef, 0, len(d.events))
	for _, e := range d.events {
		out = append(out, e)
	}
	sortEvents(out)
	return out
}

// Registry maps event names to categories for the bell.
func (d *Dispatcher) Registry() Registry {
	r := Registry{}
	for n, e := range d.events {
		r[n] = e.Category
	}
	return r
}

func (d *Dispatcher) channelOn(ev EventDef, userID int64, ch string) (bool, error) {
	if len(ev.Only) > 0 && !contains(ev.Only, ch) {
		return false, nil
	}
	if contains(ev.Locked, ch) {
		return true, nil
	}
	master, mset, err := d.store.Channel(userID, ch)
	if err != nil {
		return false, err
	}
	if mset && !master {
		return false, nil
	}
	enabled, set, err := d.store.Pref(userID, ev.PrefCategory(), ch)
	if err != nil {
		return false, err
	}
	if set {
		return enabled, nil
	}
	return contains(ev.Defaults, ch), nil
}

// Notify sends an event to one person. Each channel is tried independently;
// failures are logged with what was attempted and returned together, so a
// broken channel never hides a working one.
func (d *Dispatcher) Notify(ctx context.Context, userID int64, event string, data map[string]string) error {
	return d.NotifyChannels(ctx, userID, event, data, nil)
}

// NotifyChannels is Notify limited to some channels (nil means all), for
// alerts whose rule picks its own channels. The person's own choices still
// apply to the channels that remain.
func (d *Dispatcher) NotifyChannels(ctx context.Context, userID int64, event string, data map[string]string, only []string) error {
	ev, ok := d.events[event]
	if !ok {
		return fmt.Errorf("notifykit: unknown event %q", event)
	}
	rcpt, err := d.h.Directory(ctx, userID)
	if err != nil {
		logger.Error("notifykit: event %s: looking up user %d: %v", event, userID, err)
		return fmt.Errorf("directory lookup for user %d: %w", userID, err)
	}
	rcpt.UserID = userID
	msg, err := d.h.Render(ctx, rcpt, event, data)
	if err != nil {
		logger.Error("notifykit: event %s: rendering for user %d: %v", event, userID, err)
		return fmt.Errorf("render %s for user %d: %w", event, userID, err)
	}
	msg.Data = data
	msg.UserID = userID
	var errs []error
	record := func(ch string, err error) {
		if err != nil {
			logger.Error("notifykit: event %s to user %d over %s failed: %v", event, userID, ch, err)
			errs = append(errs, fmt.Errorf("%s: %w", ch, err))
		}
	}
	for _, ch := range AllChannels {
		if only != nil && !contains(only, ch) {
			continue
		}
		on, err := d.channelOn(ev, userID, ch)
		if err != nil {
			record(ch, fmt.Errorf("reading preference: %w", err))
			continue
		}
		if !on {
			continue
		}
		switch ch {
		case ChanInApp:
			record(ch, d.store.Add(userID, Item{Event: event, Category: ev.Category, Title: msg.Title, Body: msg.Body, Link: msg.Link, Extra: data}))
		case ChanEmail:
			if d.h.Email == nil || rcpt.Email == "" {
				continue
			}
			record(ch, d.h.Email(ctx, rcpt, event, msg))
		case ChanTelegram:
			if d.h.Telegram == nil || rcpt.TelegramChatID == 0 {
				continue
			}
			record(ch, d.h.Telegram(ctx, rcpt.TelegramChatID, msg))
		case ChanPush:
			if d.h.Push == nil {
				continue
			}
			unread, uerr := d.store.Unread(userID)
			if uerr != nil {
				logger.Warn("notifykit: unread count for user %d: %v", userID, uerr)
			}
			record(ch, d.h.Push(ctx, userID, msg, unread))
		}
	}
	return errors.Join(errs...)
}

// NotifyMany sends to several people and returns every failure.
func (d *Dispatcher) NotifyMany(ctx context.Context, userIDs []int64, event string, data map[string]string) error {
	var errs []error
	seen := map[int64]bool{}
	for _, id := range userIDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		if err := d.Notify(ctx, id, event, data); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// NotifyAdmins sends an event to every admin the product lists, except skip.
// When the product has a shared alert chat (Hooks.TenantChats) the Telegram copy
// of an admin event goes to each shared chat once instead of to each admin's linked chat.
func (d *Dispatcher) NotifyAdmins(ctx context.Context, event string, data map[string]string, skip int64) error {
	if d.h.Admins == nil {
		return errors.New("notifykit: Admins hook not set")
	}
	ids, err := d.h.Admins(ctx)
	if err != nil {
		logger.Error("notifykit: event %s: listing admins: %v", event, err)
		return fmt.Errorf("list admins: %w", err)
	}
	var keep []int64
	for _, id := range ids {
		if id != skip {
			keep = append(keep, id)
		}
	}
	ev, known := d.events[event]
	if d.h.TenantChats == nil || !known || ev.Audience != AudienceAdmin || len(ev.Only) > 0 && !contains(ev.Only, ChanTelegram) || d.h.Telegram == nil {
		return d.NotifyMany(ctx, keep, event, data)
	}
	chats, err := d.h.TenantChats(ctx)
	if err != nil {
		logger.Error("notifykit: event %s: reading the shared alert chats, using each admin's own chat: %v", event, err)
		return d.NotifyMany(ctx, keep, event, data)
	}
	if len(chats) == 0 {
		return d.NotifyMany(ctx, keep, event, data)
	}
	var errs []error
	if d.h.TenantChatsAlso {
		if err := d.NotifyMany(ctx, keep, event, data); err != nil {
			errs = append(errs, err)
		}
	} else {
		others := make([]string, 0, len(AllChannels))
		for _, ch := range AllChannels {
			if ch != ChanTelegram {
				others = append(others, ch)
			}
		}
		seen := map[int64]bool{}
		for _, id := range keep {
			if id <= 0 || seen[id] {
				continue
			}
			seen[id] = true
			if err := d.NotifyChannels(ctx, id, event, data, others); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if len(keep) == 0 {
		return errors.Join(errs...)
	}
	rcpt, err := d.h.Directory(ctx, keep[0])
	if err != nil {
		logger.Error("notifykit: event %s: looking up user %d for the shared alert chats: %v", event, keep[0], err)
		return errors.Join(append(errs, fmt.Errorf("directory lookup for user %d: %w", keep[0], err))...)
	}
	rcpt.UserID = keep[0]
	msg, err := d.h.Render(ctx, rcpt, event, data)
	if err != nil {
		logger.Error("notifykit: event %s: rendering for the shared alert chats: %v", event, err)
		return errors.Join(append(errs, fmt.Errorf("render %s for the shared alert chats: %w", event, err))...)
	}
	msg.Data = data
	msg.UserID = keep[0]
	sent := map[int64]bool{}
	for _, chat := range chats {
		if chat == 0 || sent[chat] {
			continue
		}
		sent[chat] = true
		if err := d.h.Telegram(ctx, chat, msg); err != nil {
			logger.Error("notifykit: event %s to the shared alert chat %d failed: %v", event, chat, err)
			errs = append(errs, fmt.Errorf("telegram chat %d: %w", chat, err))
		}
	}
	return errors.Join(errs...)
}

// NotifyOnce sends only the first time a (user, event, key) is seen, for
// reminders a job may run more than once. It reports whether it sent.
func (d *Dispatcher) NotifyOnce(ctx context.Context, userID int64, event, key string, data map[string]string) (bool, error) {
	os, ok := d.store.(OnceStore)
	if !ok {
		return false, errors.New("notifykit: this store does not keep once-only markers")
	}
	first, err := os.Once(userID, event, key)
	if err != nil {
		logger.Error("notifykit: dedupe of %s/%s for user %d: %v", event, key, userID, err)
		return false, err
	}
	if !first {
		return false, nil
	}
	if err := d.Notify(ctx, userID, event, data); err != nil {
		if uerr := os.Forget(userID, event, key); uerr != nil {
			logger.Error("notifykit: could not release %s/%s for user %d after a failed send: %v", event, key, userID, uerr)
		}
		return true, err
	}
	return true, nil
}

func sortEvents(list []EventDef) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && less(list[j], list[j-1]); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

func less(a, b EventDef) bool {
	ra, rb := Rank(a.Category), Rank(b.Category)
	if ra != rb {
		return ra < rb
	}
	return strings.Compare(a.Name, b.Name) < 0
}

// DataInt is a small helper for hooks reading numeric template data.
func DataInt(data map[string]string, key string) int64 {
	n, _ := strconv.ParseInt(data[key], 10, 64)
	return n
}

// SendTest sends a sample notification over one channel so a person can check
// it works. The product's Render hook is called with the event name "test".
// The person's master switch and the event preferences are ignored on purpose,
// the point is to check the route, but a channel the product has no sender for
// is reported instead of silently skipped.
func (d *Dispatcher) SendTest(ctx context.Context, userID int64, channel string) error {
	rcpt, err := d.h.Directory(ctx, userID)
	if err != nil {
		logger.Error("notifykit: test to user %d over %s: looking up user: %v", userID, channel, err)
		return fmt.Errorf("directory lookup for user %d: %w", userID, err)
	}
	rcpt.UserID = userID
	msg, err := d.h.Render(ctx, rcpt, "test", nil)
	if err != nil {
		logger.Error("notifykit: test to user %d over %s: rendering: %v", userID, channel, err)
		return fmt.Errorf("render test for user %d: %w", userID, err)
	}
	msg.UserID = userID
	var sendErr error
	switch channel {
	case ChanInApp:
		sendErr = d.store.Add(userID, Item{Event: "test", Category: d.h.TestCategory, Title: msg.Title, Body: msg.Body, Link: msg.Link})
	case ChanEmail:
		if d.h.Email == nil || rcpt.Email == "" {
			sendErr = errors.New("no email route")
		} else {
			sendErr = d.h.Email(ctx, rcpt, "test", msg)
		}
	case ChanTelegram:
		if d.h.Telegram == nil || rcpt.TelegramChatID == 0 {
			sendErr = errors.New("no telegram route")
		} else {
			sendErr = d.h.Telegram(ctx, rcpt.TelegramChatID, msg)
		}
	case ChanPush:
		if d.h.Push == nil {
			sendErr = errors.New("no push route")
		} else {
			sendErr = d.h.Push(ctx, userID, msg, 0)
		}
	default:
		sendErr = fmt.Errorf("unknown channel %q", channel)
	}
	if sendErr != nil {
		logger.Error("notifykit: test to user %d over %s failed: %v", userID, channel, sendErr)
		return fmt.Errorf("%s: %w", channel, sendErr)
	}
	return nil
}
