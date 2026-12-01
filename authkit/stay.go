package authkit

import (
	"net/http"
	"strings"
	"time"
)

const StayCookieName = "stay_for"

func StayFromRequest(r *http.Request) time.Duration {
	c, err := r.Cookie(StayCookieName)
	if err != nil {
		return RefreshTokenDuration
	}
	ttl, _ := ParseStay(strings.TrimSpace(c.Value))
	return ttl
}

func StayKeyFromRequest(r *http.Request) string {
	return StayKey(StayFromRequest(r))
}

func ResolveStay(w http.ResponseWriter, r *http.Request) time.Duration {
	raw := strings.TrimSpace(r.PostFormValue("stay"))
	if raw == "" {
		raw = strings.TrimSpace(r.Header.Get("X-Stay"))
	}
	if raw != "" {
		if ttl, ok := ParseStay(raw); ok {
			http.SetCookie(w, &http.Cookie{
				Name:     StayCookieName,
				Value:    raw,
				Path:     "/",
				Expires:  time.Now().Add(MaxRefreshDuration),
				MaxAge:   int(MaxRefreshDuration.Seconds()),
				HttpOnly: true,
				Secure:   true,
				SameSite: http.SameSiteLaxMode,
			})
			return ttl
		}
	}
	return StayFromRequest(r)
}

type StayChoice struct {
	Key      string
	LabelKey string
	Selected bool
}

func StayChoices(r *http.Request) []StayChoice {
	current := StayKeyFromRequest(r)
	out := make([]StayChoice, 0, len(StayOptions))
	for _, o := range StayOptions {
		out = append(out, StayChoice{Key: o.Key, LabelKey: "stay_" + o.Key, Selected: o.Key == current})
	}
	return out
}
