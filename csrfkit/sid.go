package csrfkit

import (
	"net/http"

	"github.com/CarlSinclair/csuit-libs/authkit"
)

// SIDFromCookies returns a SessionID func that reads the sid claim of the first
// of the named JWT cookies present. The claim is read without verifying the
// signature, which is safe here because the token is only a salt for the HMAC.
func SIDFromCookies(names ...string) func(r *http.Request) string {
	return func(r *http.Request) string {
		for _, n := range names {
			c, err := r.Cookie(n)
			if err != nil || c.Value == "" {
				continue
			}
			claims, err := authkit.UnverifiedClaims(c.Value)
			if err != nil {
				continue
			}
			if sid, _ := claims["sid"].(string); sid != "" {
				return sid
			}
		}
		return ""
	}
}
