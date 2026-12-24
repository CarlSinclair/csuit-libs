package flashkit

import (
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const (
	Success = "success"
	Error   = "error"
	Warning = "warning"
	Info    = "info"

	rawPrefix = "raw-"
)

// Message is a queued notification: a locale key with an optional argument, or
// text that is already in the visitor's language. It travels as "kind:key",
// "kind:key|arg" or "raw-kind:text".
type Message struct {
	Kind string
	Key  string
	Arg  string
	Text string
}

// Set queues a message whose text is the locale key's.
func Set(w http.ResponseWriter, kind, key string) { SetArg(w, kind, key, "") }

// SetArg queues a message with a detail: it fills the text's %s, or follows
// the text when that has none.
func SetArg(w http.ResponseWriter, kind, key, arg string) {
	v := kind + ":" + key
	if arg != "" {
		v += "|" + arg
	}
	w.Header().Set(PendingHeader, v)
}

// SetText queues text that needs no translation.
func SetText(w http.ResponseWriter, kind, text string) {
	w.Header().Set(PendingHeader, rawPrefix+kind+":"+text)
}

// Parse reads what Set, SetArg and SetText queue.
func Parse(value string) (Message, bool) {
	kind, rest, ok := strings.Cut(value, ":")
	kind, raw := strings.CutPrefix(kind, rawPrefix)
	switch kind {
	case Success, Error, Warning, Info:
	default:
		ok = false
	}
	if !ok || rest == "" {
		return Message{}, false
	}
	if raw {
		return Message{Kind: kind, Text: rest}, true
	}
	key, arg, _ := strings.Cut(rest, "|")
	return Message{Kind: kind, Key: key, Arg: arg}, true
}

// Next returns and removes the visitor's pending message.
func (k *Kit) Next(r *http.Request) (Message, bool) {
	v, ok := k.Take(r)
	if !ok {
		return Message{}, false
	}
	m, ok := Parse(v)
	if !ok {
		logger.Error("flashkit: stored message is not readable path=%s len=%d", r.URL.Path, len(v))
	}
	return m, ok
}

// Resolve is the text to show, given the visitor's translator.
func (m Message) Resolve(tr func(string) string) string {
	if m.Text != "" {
		return m.Text
	}
	text := tr(m.Key)
	switch {
	case m.Arg == "":
		return text
	case strings.Contains(text, "%s"):
		return fmt.Sprintf(text, m.Arg)
	}
	return text + " " + m.Arg
}

// Toast is the markup ui-shell.js turns into a notification. With ms at zero
// the script picks how long it stays.
func Toast(kind, text string, ms int) template.HTML {
	if text == "" {
		return ""
	}
	dur := ""
	if ms > 0 {
		dur = ` data-duration="` + strconv.Itoa(ms) + `"`
	}
	return template.HTML(`<template data-flash-toast data-type="` + template.HTMLEscapeString(kind) + `"` + dur + `>` + template.HTMLEscapeString(text) + `</template>`)
}

// ErrorQueued reports whether a response carries an error message, which makes
// its redirect a failure.
func ErrorQueued(h http.Header) bool {
	m, ok := Parse(h.Get(PendingHeader))
	return ok && m.Kind == Error
}
