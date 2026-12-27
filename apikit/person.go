package apikit

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// AppHeader marks a request made by the product's own app with the session of
// the person signed in to it, instead of an API key. A page on another site
// cannot send it: a custom header needs a CORS preflight, and the products do
// not allow this one. That is what protects the session cookie here, because
// the CSRF guard leaves the API alone.
const AppHeader = "X-App-Session"

// Person is someone signed in to the product.
type Person struct {
	ID     int64
	Name   string
	Scopes []string
	// User is the product's own user record, for a handler that needs it.
	User any
}

// Me is what the app shows and hides things by.
type Me struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Scopes []string `json:"scopes"`
}

// AcceptApp lets the product's own app use the API with the session of the
// person signed in to it. person reports who that is, or nil without an error
// when nobody is. It works whether or not API keys are enabled. Call it while
// the routes are being registered.
func (a *Authenticator) AcceptApp(person func(w http.ResponseWriter, r *http.Request) (*Person, error)) {
	a.person = person
}

func sameSite(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "cross-site", "same-site":
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

// personKey resolves the signed-in person of an app request into a key that
// carries what this person may do. It answers the request itself when it
// returns nil. The key's id is the person's id below zero, so limits and
// idempotency records never mix with a real key's.
func (a *Authenticator) personKey(w http.ResponseWriter, r *http.Request) *Key {
	if !sameSite(r) {
		logger.Warn("apikit: app request from another site refused path=%s origin=%q loc=%s", r.URL.Path, r.Header.Get("Origin"), logger.LocationFromRequest(r))
		WriteError(w, http.StatusForbidden, "cross_site", "this request must come from the app itself")
		return nil
	}
	p, err := a.person(w, r)
	if err != nil {
		WriteInternal(w, "app session lookup", err)
		return nil
	}
	if p == nil {
		WriteError(w, http.StatusUnauthorized, "signed_out", "sign in again")
		return nil
	}
	return &Key{ID: -p.ID, Label: p.Name, Scopes: p.Scopes, CreatedBy: p.ID, Person: p}
}

func (a *Authenticator) fromApp(r *http.Request) bool {
	return a.person != nil && r.Header.Get(AppHeader) != "" && BearerToken(r) == ""
}

// HandlePerson mounts an operation only the product's own app may use, with a
// signed-in person. It is not part of the public API: it stays out of the
// specification and the MCP tools, and an API key is refused. The handler
// writes its own audit entry.
func (g *Registry) HandlePerson(method, path, scope string, h HandlerFunc) {
	g.mount(method, path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.auth.fromApp(r) {
			WriteError(w, http.StatusForbidden, "app_only", "this operation is only for the app")
			return
		}
		k := g.auth.personKey(w, r)
		if k == nil || !g.auth.admit(w, r, k, scope) {
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, k)), k)
	}))
}

// HandleMe mounts GET /api/v1/me, which tells the app who is signed in and what
// they may do.
func (g *Registry) HandleMe() {
	g.HandlePerson(http.MethodGet, "/api/v1/me", "", func(w http.ResponseWriter, _ *http.Request, k *Key) {
		scopes := k.Scopes
		if scopes == nil {
			scopes = []string{}
		}
		WriteJSON(w, http.StatusOK, Me{ID: k.Person.ID, Name: k.Person.Name, Scopes: scopes})
	})
}
