package connect

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const stateCookie = "csuit_connect_state"

var ErrDenied = errors.New("connect: the connection was declined")

func Begin(w http.ResponseWriter, r *http.Request, provider, callback, label string) error {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Errorf("connect: state generation: %w", err)
	}
	state := hex.EncodeToString(b)
	http.SetCookie(w, &http.Cookie{Name: stateCookie, Value: state, Path: "/", MaxAge: 600, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	q := url.Values{}
	q.Set("callback", callback)
	q.Set("state", state)
	q.Set("bot", label)
	http.Redirect(w, r, strings.TrimRight(provider, "/")+"/connect/authorize?"+q.Encode(), http.StatusSeeOther)
	return nil
}

func Complete(w http.ResponseWriter, r *http.Request, provider, callback string) (string, error) {
	c, err := r.Cookie(stateCookie)
	http.SetCookie(w, &http.Cookie{Name: stateCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	q := r.URL.Query()
	if err != nil || c.Value == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(q.Get("state"))) != 1 {
		return "", errors.New("connect: state mismatch or expired")
	}
	if q.Get("error") != "" {
		return "", ErrDenied
	}
	code := q.Get("code")
	if code == "" {
		return "", errors.New("connect: no code returned")
	}
	return Exchange(r.Context(), provider, code, callback)
}

func Exchange(ctx context.Context, provider, code, callback string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	form := url.Values{"code": {code}, "callback": {callback}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(provider, "/")+"/connect/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("connect: build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		logger.Error("connect: token request to %s failed: %v", provider, err)
		return "", fmt.Errorf("connect: token request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return "", fmt.Errorf("connect: read token response: %w", err)
	}
	var out struct {
		Key   string `json:"key"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("connect: token response unreadable (status %d): %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || out.Key == "" {
		logger.Error("connect: token exchange refused by %s status=%d error=%q", provider, resp.StatusCode, out.Error)
		return "", fmt.Errorf("connect: token exchange refused (status %d): %s", resp.StatusCode, out.Error)
	}
	return out.Key, nil
}
