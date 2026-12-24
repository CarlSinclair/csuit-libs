package httpkit

import (
	"crypto/subtle"
	"net/http"
	"os"
	"strings"
)

// InternalSecretHeader carries the secret a tenant and its controller share.
const InternalSecretHeader = "X-Internal-Secret"

// InternalSecretMatches reports whether a request carries want. An empty want
// never matches.
func InternalSecretMatches(r *http.Request, want string) bool {
	want = strings.TrimSpace(want)
	given := strings.TrimSpace(r.Header.Get(InternalSecretHeader))
	return want != "" && given != "" && subtle.ConstantTimeCompare([]byte(given), []byte(want)) == 1
}

// InternalSecretOK checks a request against this tenant's own INTERNAL_API_SECRET.
func InternalSecretOK(r *http.Request) bool {
	return InternalSecretMatches(r, os.Getenv("INTERNAL_API_SECRET"))
}
