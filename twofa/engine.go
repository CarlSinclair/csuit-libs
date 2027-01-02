package twofa

import (
	"errors"
	"fmt"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/passkeys"
)

// Subject is what the Engine needs to know about a person to work out which
// second factors apply to them.
type Subject struct {
	ID             int64
	Email          string
	TOTPOn         bool
	TelegramLinked bool
}

// Engine answers the app-independent questions of the sign-in second step:
// which methods are enabled, whether a step is required, and the status shown
// on the settings page. The app supplies its prefs store and nothing else.
type Engine struct {
	Prefs SQLPrefs
}

func (e Engine) Get(userID int64) Prefs           { return e.Prefs.Get(userID) }
func (e Engine) Save(userID int64, p Prefs) error { return e.Prefs.Save(userID, p) }
func (e Engine) Delete(userID int64)              { e.Prefs.Delete(userID) }

func (e Engine) Enabled(s Subject) (Prefs, []Method) {
	p := e.Prefs.Get(s.ID)
	return p, p.Enabled(s.TOTPOn, s.TelegramLinked)
}

// Proof lists the methods that can confirm a sensitive action at this address.
// A passkey lookup that fails is an error, because without it email would pass
// for the best method the account has.
func (e Engine) Proof(s Subject, host string) (Prefs, []Method, error) {
	p, enabled := e.Enabled(s)
	n, err := passkeys.CountUsable(e.Prefs.DB(), s.ID, host)
	if err != nil {
		return p, nil, err
	}
	if n > 0 {
		enabled = append(enabled, MethodPasskey)
	}
	return p, p.ProofMethods(enabled), nil
}

func (e Engine) hasPasskey(userID int64, host string) bool {
	n, err := passkeys.CountUsable(e.Prefs.DB(), userID, host)
	if err != nil {
		logger.Error("2FA passkey count failed user_id=%d host=%s err=%v", userID, host, err)
		return false
	}
	return n > 0
}

func (e Engine) SignIn(s Subject, host string) (Prefs, []Method) {
	p, enabled := e.Enabled(s)
	if e.hasPasskey(s.ID, host) {
		enabled = append(enabled, MethodPasskey)
	}
	return p, enabled
}

// OnlyEmailLeft reports whether the person's sign-in methods are all email,
// which is what a "2FA required" policy treats as unmet.
func (e Engine) OnlyEmailLeft(s Subject, host string) bool {
	_, enabled := e.SignIn(s, host)
	for _, m := range enabled {
		if m != MethodEmail {
			return false
		}
	}
	return true
}

func (e Engine) RequiredVia(s Subject, v Via, host string) bool {
	p, enabled := e.SignIn(s, host)
	return p.NeedsStep(v, enabled)
}

func (e Engine) Required(s Subject, viaPasskey bool, host string) bool {
	if viaPasskey {
		return e.RequiredVia(s, ViaPasskey, host)
	}
	return e.RequiredVia(s, ViaPassword, host)
}

func (e Engine) Status(s Subject, host string) Status {
	st := Summarize(s.TOTPOn, s.TelegramLinked, e.hasPasskey(s.ID, host))
	prefs, enabled := e.Enabled(s)
	st.Require = prefs.RequireLogin(enabled)
	st.All = prefs.All
	return st
}

// EmailLink starts an email approval and hands the link to deliver. When
// delivery fails the approval is discarded so no unusable token lingers.
func (e Engine) EmailLink(tenant string, s Subject, base string, deliver func(link string) error) (token, secret string, err error) {
	if strings.TrimSpace(s.Email) == "" {
		return "", "", errors.New("no email address on the account")
	}
	token, secret, err = StartEmailApproval(tenant, s.ID)
	if err != nil {
		return "", "", err
	}
	link := strings.TrimRight(base, "/") + "/auth/2fa/email/link?t=" + token
	if err := deliver(link); err != nil {
		DiscardEmailApproval(tenant, s.ID, token)
		return "", "", fmt.Errorf("delivering the 2FA approval email for user %d: %w", s.ID, err)
	}
	return token, secret, nil
}
