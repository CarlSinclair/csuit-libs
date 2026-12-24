package ssokit

import (
	"errors"

	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/CarlSinclair/csuit-libs/logger"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	ProvisionPath    = "/_sso/provision"
	ProvisionSubject = "provision"
	ExportPath       = "/_sso/export"
	LinkPath         = "/_sso/link"
	StatusErase      = "erase"
	LinkCompletePath = "/link/complete"
)

// IsServerCall reports whether path is one CSuit calls itself, signed with its
// own token: such a request has no browser session and so no CSRF token.
func IsServerCall(path string) bool { return path == ProvisionPath || path == ExportPath }

type Profile struct {
	Sub           string `json:"sub"`
	UID           string `json:"uid,omitempty"`
	Handle        string `json:"handle,omitempty"`
	Email         string `json:"email,omitempty"`
	EmailVerified bool   `json:"email_verified,omitempty"`
	Name          string `json:"name,omitempty"`
	Lang          string `json:"lang,omitempty"`
	TelegramID    int64  `json:"telegram_id,omitempty"`
	Status        string `json:"status,omitempty"`
}

type ProvisionReply struct {
	UID string `json:"uid"`
}

type ProvisionFunc func(ctx context.Context, p Profile) (uid string, err error)

type Hooks struct {
	Erase  func(ctx context.Context, uid string) error
	Export func(ctx context.Context, uid string) (map[string]any, error)
}

type ErrGone struct{ UID string }

var ErrUnsupported = fmt.Errorf("application does not manage local accounts")

func (e ErrGone) Error() string { return fmt.Sprintf("local user %s no longer exists", e.UID) }

func ProvisionHandler(verify func(r *http.Request, raw string) (Claims, error), fn ProvisionFunc, h Hooks) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		raw, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !found {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		claims, err := verify(r, raw)
		if err != nil || claims.Subject() != ProvisionSubject {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var prof Profile
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&prof); err != nil || prof.Sub == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if prof.Status == StatusErase {
			if h.Erase == nil || prof.UID == "" {
				http.Error(w, "not supported", http.StatusNotImplemented)
				return
			}
			if err := h.Erase(r.Context(), prof.UID); err != nil {
				http.Error(w, "erase failed", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(ProvisionReply{UID: prof.UID})
			return
		}
		uid, err := fn(r.Context(), prof)
		if err != nil {
			if _, gone := err.(ErrGone); gone {
				http.Error(w, "gone", http.StatusGone)
				return
			}
			if errors.Is(err, ErrUnsupported) {
				http.Error(w, "no local account yet", http.StatusNotFound)
				return
			}
			http.Error(w, "provision failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ProvisionReply{UID: uid})
	})
}

var provisionHTTP = &http.Client{Timeout: 15 * time.Second}

func SetProvisionHTTPClient(c *http.Client) { provisionHTTP = c }

func Provision(ctx context.Context, origin, bearer string, p Profile) (string, error) {
	body, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("encode profile sub=%s: %w", p.Sub, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+ProvisionPath, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build provision request %s: %w", origin, err)
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	resp, err := provisionHTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("provision call %s sub=%s: %w", origin, p.Sub, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusGone {
		return "", ErrGone{UID: p.UID}
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		return "", ErrUnsupported
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("provision call %s sub=%s: status %d", origin, p.Sub, resp.StatusCode)
	}
	var rep ProvisionReply
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<12)).Decode(&rep); err != nil || rep.UID == "" {
		return "", fmt.Errorf("provision reply %s sub=%s: empty or unreadable uid (%v)", origin, p.Sub, err)
	}
	return rep.UID, nil
}

var ErrLinkTaken = fmt.Errorf("that account is already linked to another single sign-on account")

func CompleteLink(ctx context.Context, issuer, clientID, clientSecret, token, uid string) error {
	body, err := json.Marshal(map[string]string{"token": token, "uid": uid})
	if err != nil {
		return fmt.Errorf("encode link completion: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(issuer, "/")+LinkCompletePath, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build link completion: %w", err)
	}
	req.SetBasicAuth(clientID, clientSecret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := provisionHTTP.Do(req)
	if err != nil {
		return fmt.Errorf("link completion call uid=%s: %w", uid, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusConflict:
		return ErrLinkTaken
	case http.StatusGone:
		return fmt.Errorf("the link request expired or was already used")
	}
	return fmt.Errorf("link completion call uid=%s: status %d", uid, resp.StatusCode)
}

func ExportHandler(verify func(r *http.Request, raw string) (Claims, error), h Hooks) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || h.Export == nil {
			http.Error(w, "not supported", http.StatusNotImplemented)
			return
		}
		raw, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !found {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		claims, err := verify(r, raw)
		if err != nil || claims.Subject() != ProvisionSubject {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var prof Profile
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&prof); err != nil || prof.UID == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		data, err := h.Export(r.Context(), prof.UID)
		if err != nil {
			http.Error(w, "export failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(data)
	})
}

func Export(ctx context.Context, origin, bearer, uid string) (map[string]any, error) {
	body, err := json.Marshal(Profile{UID: uid})
	if err != nil {
		return nil, fmt.Errorf("encode export request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+ExportPath, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build export request %s: %w", origin, err)
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	resp, err := provisionHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("export call %s uid=%s: %w", origin, uid, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("export call %s uid=%s: status %d", origin, uid, resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("export reply %s uid=%s: %w", origin, uid, err)
	}
	return out, nil
}

func pendingLinkCookie() string { return "sso_link" }

func SetPendingLink(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{Name: pendingLinkCookie(), Value: token, Path: "/", MaxAge: 300, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

func PendingLink(r *http.Request) string {
	c, err := r.Cookie(pendingLinkCookie())
	if err != nil {
		return ""
	}
	return c.Value
}

func FinishLink(w http.ResponseWriter, r *http.Request, issuer, clientID, clientSecret, uid string) (bool, error) {
	token := PendingLink(r)
	if token == "" {
		return false, nil
	}
	http.SetCookie(w, &http.Cookie{Name: pendingLinkCookie(), Value: "", Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	if err := CompleteLink(r.Context(), issuer, clientID, clientSecret, token, uid); err != nil {
		return true, err
	}
	return true, nil
}

func CompleteAndRedirect(w http.ResponseWriter, r *http.Request, issuer, clientID, clientSecret, uid string) bool {
	found, err := FinishLink(w, r, issuer, clientID, clientSecret, uid)
	if !found {
		return false
	}
	result := "ok"
	switch {
	case errors.Is(err, ErrLinkTaken):
		result = "taken"
	case err != nil:
		logger.Error("sso link completion client=%s uid=%s: %v", clientID, uid, err)
		result = "failed"
	}
	http.Redirect(w, r, strings.TrimRight(issuer, "/")+"/dashboard?link="+result, http.StatusSeeOther)
	return true
}

type LinkConfig func(r *http.Request) (issuer, clientID, clientSecret string, ok bool)

func LinkStart(cfg LinkConfig, loginPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if t := strings.TrimSpace(r.URL.Query().Get("t")); t != "" {
			if _, _, _, ok := cfg(r); ok {
				SetPendingLink(w, t)
			}
		}
		http.Redirect(w, r, loginPath, http.StatusSeeOther)
	}
}

func LinkMiddleware(next http.Handler, cfg LinkConfig, uid func(w http.ResponseWriter, r *http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && PendingLink(r) != "" && !strings.HasPrefix(r.URL.Path, "/static/") && !strings.HasPrefix(r.URL.Path, "/assets/") {
			if issuer, id, secret, ok := cfg(r); ok {
				if u := uid(w, r); u != "" && CompleteAndRedirect(w, r, issuer, id, secret, u) {
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
