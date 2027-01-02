package account

import (
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"net/http"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/passkeys"
	"github.com/CarlSinclair/csuit-libs/twofa"
)

type Step = twofa.Step[*Subject]

type Security struct {
	Passkeys     []passkeys.Info
	Sessions     []passkeys.SessionInfo
	HasPasskey   bool
	Require      bool
	All          bool
	Email        string
	HasPassword  bool
	TOTPOn       bool
	TOTPSetup    bool
	QR           template.URL
	Secret       string
	RecoveryLeft int
	TGAvail      bool
	TGLinked     bool
	TGPhoto      string
	TGUsername   string
	Count        int
}

// HasFactor reports whether a method besides email is connected, which is when
// connecting another one asks for a proof.
func (s Security) HasFactor() bool { return s.TOTPOn || s.TGLinked || s.HasPasskey }

func (k *Kit) Step(r *http.Request) (*Step, string) { return k.step.Pending(r) }

func (k *Kit) passkeyHandlers() *passkeys.Handlers {
	return &passkeys.Handlers{
		Svc:         k.pk,
		Tag:         "ACCOUNT",
		SettingsURL: "/account",
		ClientIP:    k.ip,
		LoadUser: func(id int64) (passkeys.LoginUser, error) {
			s, ok, err := k.cfg.Load(id)
			if err != nil {
				return passkeys.LoginUser{}, err
			}
			if !ok {
				return passkeys.LoginUser{}, sql.ErrNoRows
			}
			return passkeys.LoginUser{ID: s.ID, Raw: s}, nil
		},
		Start2FA: func(w http.ResponseWriter, r *http.Request, lu passkeys.LoginUser) (string, error) {
			return "", errors.New("a passkey sign-in never needs a second step")
		},
		IssueSession: func(w http.ResponseWriter, r *http.Request, lu passkeys.LoginUser) (string, string, error) {
			s := lu.Raw.(Subject)
			if err := k.Issue(w, r, s); err != nil {
				logger.Error("%s auth: passkey sign-in could not issue a session for %d: %v", k.cfg.Name, s.ID, err)
				return "", "system_error", nil
			}
			return k.dest(w, r, s.ID), "", nil
		},
		CurrentUser: func(r *http.Request) (int64, string, bool) {
			cur, err := k.Current(nil, r)
			if err != nil || cur == nil {
				return 0, "", false
			}
			return cur.ID, cur.Email, true
		},
		Record: func(r *http.Request, userID int64, action, detail string) {
			k.audit(r, userID, action+" "+detail)
		},
		Flash: func(w http.ResponseWriter, r *http.Request, kind, key string) {
			if k.cfg.Flash != nil {
				k.cfg.Flash(w, kind, key)
			}
		},
		Proof: func(r *http.Request, userID int64) string {
			a, err := k.row(userID)
			if err != nil {
				logger.Error("%s auth: account lookup before removing a passkey user=%d: %v", k.cfg.Name, userID, err)
				return "system_error"
			}
			if !k.confirmAction(r, a, true) {
				return "auth_failed"
			}
			return ""
		},
		StepUser: k.step.PasskeyUser,
		StepDone: k.step.PasskeyDone,
	}
}

func (k *Kit) requireJSON(next http.HandlerFunc) http.HandlerFunc {
	return k.sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		cur, err := k.Current(w, r)
		if err != nil {
			logger.Error("%s auth: session lookup for %s: %v", k.cfg.Name, r.URL.Path, err)
			http.Error(w, "unavailable", http.StatusInternalServerError)
			return
		}
		if cur == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	})
}

func (k *Kit) Routes(mux *http.ServeMux) {
	if len(k.cfg.Apps) > 0 {
		mux.HandleFunc("GET "+passkeys.AssetLinksPath, k.pk.AssetLinks)
	}
	mux.HandleFunc("POST /auth/passkey/begin", k.sameOrigin(k.pkh.LoginBegin))
	mux.HandleFunc("POST /auth/passkey/finish", k.sameOrigin(k.pkh.LoginFinish))
	mux.HandleFunc("POST /auth/2fa/passkey/finish", k.sameOrigin(k.pkh.StepFinish))
	mux.HandleFunc("POST /auth/password", k.sameOrigin(k.loginPassword))
	mux.HandleFunc("POST /auth/2fa/totp", k.sameOrigin(k.step.Code))
	mux.HandleFunc("POST /auth/2fa/password", k.sameOrigin(k.step.Password))
	mux.HandleFunc("GET /auth/2fa/email/start", k.step.EmailStart)
	mux.HandleFunc("GET /auth/2fa/telegram/start", k.step.TelegramStart)
	mux.HandleFunc("GET /auth/2fa/poll", k.step.Poll)
	mux.HandleFunc("GET /auth/2fa/email/link", k.emailLink)
	mux.HandleFunc("POST /auth/2fa/email/link", k.sameOrigin(k.emailLink))
	mux.HandleFunc("POST /auth/telegram/start", k.sameOrigin(k.tgLoginStart))
	mux.HandleFunc("GET /auth/telegram/poll", k.tgLoginPoll)
	mux.HandleFunc("POST "+TelegramWebhookPath, k.tg.Webhook)
	mux.HandleFunc("POST /internal/telegram", k.tg.HandleRelay)
	mux.HandleFunc("GET /2fa/confirm/config", k.confirm.Config)
	mux.HandleFunc("POST /2fa/confirm/code", k.sameOrigin(k.confirm.Code))
	mux.HandleFunc("POST /2fa/confirm/passkey/begin", k.sameOrigin(k.confirm.PasskeyBegin))
	mux.HandleFunc("POST /2fa/confirm/passkey/finish", k.sameOrigin(k.confirm.PasskeyFinish))
	mux.HandleFunc("GET /2fa/confirm/start", k.confirm.Start)
	mux.HandleFunc("GET /2fa/confirm/poll", k.confirm.Poll)
	mux.HandleFunc("GET /2fa/confirm/email/send", k.confirm.EmailSend)
	mux.HandleFunc("POST /account/passkey/begin", k.requireJSON(k.pkh.AddBegin))
	mux.HandleFunc("POST /account/passkey/finish", k.requireJSON(k.pkh.AddFinish))
	mux.HandleFunc("POST /account/passkey/delete", k.requireJSON(k.pkh.Delete))
	mux.HandleFunc("POST /account/session/revoke", k.requireJSON(k.pkh.SessionRevoke))
	mux.HandleFunc("POST /account/password", k.guard(k.savePassword))
	mux.HandleFunc("POST /account/totp/begin", k.guard(k.totpBegin))
	mux.HandleFunc("POST /account/totp/enable", k.guard(k.totpEnable))
	mux.HandleFunc("POST /account/totp/disable", k.guard(k.totpDisable))
	mux.HandleFunc("POST /account/recovery", k.guard(k.recoveryRegenerate))
	mux.HandleFunc("POST /account/2fa/prefs", k.guard(k.savePrefs))
	mux.HandleFunc("GET "+telegramPhotoPath, k.guard(k.telegramPhoto))
	mux.HandleFunc("POST /account/telegram/link", k.guard(k.telegramLink))
	mux.HandleFunc("POST /account/telegram/unlink", k.guard(k.telegramUnlink))
	mux.HandleFunc("POST /account/sessions/revoke-others", k.guard(k.revokeOthers))
	mux.HandleFunc("POST /account/email", k.guard(k.emailChange))
	mux.HandleFunc("GET /account/email/confirm", k.guard(k.emailConfirm))
	mux.Handle("GET "+passkeys.JSPath, passkeys.JSHandler())
	mux.Handle("GET "+twofa.PasskeyStepJSPath, twofa.PasskeyStepJSHandler())
	mux.Handle("GET "+twofa.TelegramJSPath, twofa.TelegramJSHandler())
	mux.Handle("GET "+twofa.ConfirmJSPath, twofa.ConfirmJSHandler())
}

func (k *Kit) Security(r *http.Request, id int64) (Security, error) {
	var out Security
	pks, err := k.pk.ListFor(id, hostOf(r))
	if err != nil {
		return out, fmt.Errorf("%s passkeys for %d: %w", k.cfg.Name, id, err)
	}
	out.Passkeys = pks
	for _, p := range pks {
		if !p.Stale {
			out.HasPasskey = true
		}
	}
	cur := ""
	if c, cerr := r.Cookie(k.cfg.Prefix); cerr == nil {
		cur = c.Value
	}
	if out.Sessions, err = k.pk.ListSessions(id, cur); err != nil {
		return out, fmt.Errorf("%s sessions for %d: %w", k.cfg.Name, id, err)
	}
	a, err := k.row(id)
	if err != nil {
		return out, err
	}
	p, enabled := k.methodsFor(a, r)
	out.Require = p.RequireLogin(enabled)
	out.All = p.All
	out.Email = a.Email
	out.HasPassword = a.Hash != ""
	out.TOTPOn = a.TOTPOn
	out.TOTPSetup = a.TOTPSetup()
	out.TGAvail = k.tg.Ready()
	out.TGLinked = a.TG > 0
	if out.TGLinked && out.TGAvail {
		out.TGPhoto = telegramPhotoPath
		out.TGUsername = k.telegramName(r.Context(), a)
	}
	out.Count = 1
	if out.TGLinked {
		out.Count++
	}
	if len(out.Passkeys) > 0 {
		out.Count++
	}
	if out.TOTPOn {
		out.Count++
	}
	if out.TOTPSetup {
		qr, qerr := twofa.QRDataURL(k.cfg.Name, a.TOTPSecret, a.Email)
		if qerr != nil {
			return out, fmt.Errorf("%s TOTP QR for %d: %w", k.cfg.Name, id, qerr)
		}
		out.QR, out.Secret = template.URL(qr), a.TOTPSecret
	}
	if out.RecoveryLeft, err = k.unusedRecoveryCodes(id); err != nil {
		return out, err
	}
	return out, nil
}

func (k *Kit) SetRequire(id int64, on bool) error {
	p := k.prefs.Get(id)
	p.Require = &on
	if err := k.prefs.Save(id, p); err != nil {
		return fmt.Errorf("%s 2FA preference for %d: %w", k.cfg.Name, id, err)
	}
	return nil
}

// HasSecondFactor reports whether the account has a sign-in factor beyond the
// emailed link and the password: an authenticator app, a linked Telegram chat
// or a usable passkey.
func (k *Kit) HasSecondFactor(r *http.Request, id int64) (bool, error) {
	a, err := k.row(id)
	if err != nil {
		return false, err
	}
	_, enabled := k.methodsFor(a, r)
	for _, m := range enabled {
		if m != twofa.MethodEmail && m != twofa.MethodPassword {
			return true, nil
		}
	}
	return false, nil
}
