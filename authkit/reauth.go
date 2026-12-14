package authkit

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// SessionEndedHeader marks the 401 a script request gets when its session is
// gone. The shared reauth script keys on it.
const SessionEndedHeader = "X-Session-Ended"

// ScriptRequest reports whether the request came from page script (fetch or
// XHR) rather than from the browser navigating, so it can be answered with a
// status code instead of a redirect to the login page.
func ScriptRequest(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("X-Requested-With"), "XMLHttpRequest") {
		return true
	}
	if r.Header.Get("Sec-Fetch-Dest") == "empty" {
		return true
	}
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

// Deny answers a request that has no live session: a 401 JSON the shared
// reauth script turns into a sign-in dialog for script requests, and a 303 to
// loginURL for page navigations.
func Deny(w http.ResponseWriter, r *http.Request, loginURL string) {
	if !ScriptRequest(r) {
		http.Redirect(w, r, loginURL, http.StatusSeeOther)
		return
	}
	w.Header().Set(SessionEndedHeader, "1")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnauthorized)
	if _, err := w.Write([]byte(`{"error":"session_ended","reauth":true}`)); err != nil {
		logger.Warn("authkit: writing session-ended response failed path=%s: %v", r.URL.Path, err)
	}
}

// Reauth signs a user back in from the dialog the shared reauth script shows
// when a session has ended. It needs no surviving cookie: the user types the
// email and password, Verify applies the app's own password checks (no second
// factor is asked: the dialog only restores a session the user already held),
// and a new session replaces the lost one.
type Reauth struct {
	Sessions *CookieSessions

	// Verify checks the email and password and returns the user. A non-empty
	// errKey rejects the attempt without an error: the keys the dialog knows
	// are invalid_credentials, account_disabled and rate_limited. err is for
	// failures of the check itself.
	Verify func(r *http.Request, identity, password string) (userID int64, errKey string, err error)

	// CSRF returns the request-forgery token for the new session id, so the
	// script can replay the interrupted request with a valid one.
	CSRF func(sid string) string

	// Location describes where the session started, for the sessions list.
	Location func(r *http.Request) string
}

func (h *Reauth) reply(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		logger.Warn("authkit: writing reauth response failed: %v", err)
	}
}

func (h *Reauth) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.reply(w, http.StatusMethodNotAllowed, map[string]any{"error": "invalid_request"})
		return
	}
	if err := r.ParseForm(); err != nil {
		logger.Warn("authkit: reauth form unreadable loc=%s: %v", logger.LocationFromRequest(r), err)
		h.reply(w, http.StatusBadRequest, map[string]any{"error": "invalid_request"})
		return
	}
	identity := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")
	if identity == "" || password == "" {
		h.reply(w, http.StatusUnauthorized, map[string]any{"error": "invalid_credentials"})
		return
	}
	uid, errKey, err := h.Verify(r, identity, password)
	if err != nil {
		logger.Error("authkit: reauth check failed identity=%q loc=%s: %v", identity, logger.LocationFromRequest(r), err)
		h.reply(w, http.StatusInternalServerError, map[string]any{"error": "system_error"})
		return
	}
	if errKey != "" {
		status := http.StatusUnauthorized
		switch errKey {
		case "account_disabled":
			status = http.StatusForbidden
		case "rate_limited":
			status = http.StatusTooManyRequests
		}
		logger.Warn("authkit: reauth rejected identity=%q reason=%s loc=%s", identity, errKey, logger.LocationFromRequest(r))
		h.reply(w, status, map[string]any{"error": errKey})
		return
	}
	location := ""
	if h.Location != nil {
		location = h.Location(r)
	}
	sid, err := h.Sessions.Start(w, r, uid, location)
	if err != nil {
		logger.Error("authkit: reauth could not start a session user=%d loc=%s: %v", uid, logger.LocationFromRequest(r), err)
		h.reply(w, http.StatusInternalServerError, map[string]any{"error": "system_error"})
		return
	}
	body := map[string]any{"ok": true}
	if h.CSRF != nil {
		body["csrf"] = h.CSRF(sid)
	}
	logger.Info("authkit: reauth ok user=%d loc=%s", uid, logger.LocationFromRequest(r))
	h.reply(w, http.StatusOK, body)
}
