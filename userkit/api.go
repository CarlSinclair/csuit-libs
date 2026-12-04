package userkit

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/CarlSinclair/csuit-libs/logger"
)

type Actor struct {
	ID    int64
	Email string
}

type Mount struct {
	Svc   *Service
	Actor func(r *http.Request) (Actor, bool)
}

func (m Mount) audit(r *http.Request, a Actor, action string, kv ...any) {
	if m.Svc.cfg.Audit != nil {
		m.Svc.cfg.Audit(r, a.ID, action, kv...)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		logger.Error("userkit: writing response failed: %v", err)
	}
}

func (m Mount) fail(w http.ResponseWriter, what string, err error) {
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Code: "internal", Status: http.StatusInternalServerError, Err: err}
	}
	if e.Status >= 500 {
		logger.Error("%s: %s failed: %v", m.Svc.cfg.Product, what, err)
		writeJSON(w, e.Status, map[string]any{"error": map[string]any{"code": "internal", "status": e.Status}})
		return
	}
	logger.Warn("%s: %s refused: %s", m.Svc.cfg.Product, what, e.Code)
	writeJSON(w, e.Status, map[string]any{"error": map[string]any{"code": e.Code, "status": e.Status}})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		logger.Warn("userkit: unreadable request body: %v", err)
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"code": "bad_request", "status": 400}})
		return false
	}
	return true
}

func (m Mount) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", m.guard(m.list))
	mux.HandleFunc("GET /meta", m.guard(m.meta))
	mux.HandleFunc("POST /{$}", m.guard(m.create))
	mux.HandleFunc("PATCH /{id}", m.guard(m.update))
	mux.HandleFunc("POST /{id}/reset", m.guard(m.reset))
	mux.HandleFunc("DELETE /{id}", m.guard(m.remove))
	return mux
}

func (m Mount) guard(h func(http.ResponseWriter, *http.Request, Actor)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a, ok := m.Actor(r)
		if !ok {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": map[string]any{"code": "forbidden", "status": 403}})
			return
		}
		h(w, r, a)
	}
}

func (m Mount) meta(w http.ResponseWriter, r *http.Request, a Actor) {
	c := m.Svc.cfg
	roles := make([]map[string]any, 0, len(c.Roles))
	for _, ro := range c.Roles {
		roles = append(roles, map[string]any{"name": ro.Name, "admin": ro.Admin})
	}
	pages := make([]string, 0, len(c.Pages))
	for _, p := range c.Pages {
		pages = append(pages, p.Key)
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": roles, "defaultRole": c.DefaultRole, "pages": pages, "defaultPages": c.DefaultPages, "passwordMode": c.PasswordMode, "hasName": c.HasName, "canDisable": c.CanDisable, "minPassword": c.MinPassword, "self": a.ID})
}

func (m Mount) list(w http.ResponseWriter, r *http.Request, a Actor) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	per, _ := strconv.Atoi(r.URL.Query().Get("per"))
	users, total, err := m.Svc.List(r.Context(), ListQuery{Page: page, PerPage: per, Query: r.URL.Query().Get("q")})
	if err != nil {
		m.fail(w, "list users", err)
		return
	}
	if users == nil {
		users = []User{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users, "total": total, "self": a.ID})
}

func (m Mount) create(w http.ResponseWriter, r *http.Request, a Actor) {
	var in struct {
		Name     string   `json:"name"`
		Email    string   `json:"email"`
		Role     string   `json:"role"`
		Password string   `json:"password"`
		Pages    []string `json:"pages"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	u, cred, err := m.Svc.Create(r.Context(), r, NewUser{Name: in.Name, Email: in.Email, Role: in.Role, Password: in.Password, Pages: in.Pages})
	if err != nil {
		m.fail(w, "create user "+in.Email, err)
		return
	}
	logger.Info("%s: user %q created by %s with role %s", m.Svc.cfg.Product, u.Email, a.Email, u.Role)
	m.audit(r, a, "user/create", "target", u.ID, "email", u.Email, "role", u.Role)
	writeJSON(w, http.StatusCreated, map[string]any{"user": u, "credential": cred})
}

func (m Mount) targetID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]any{"code": "not_found", "status": 404}})
		return 0, false
	}
	return id, true
}

func (m Mount) update(w http.ResponseWriter, r *http.Request, a Actor) {
	id, ok := m.targetID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name     *string   `json:"name"`
		Email    *string   `json:"email"`
		Role     *string   `json:"role"`
		Disabled *bool     `json:"disabled"`
		Pages    *[]string `json:"pages"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	u, err := m.Svc.Update(r.Context(), a.ID, id, Patch{Name: in.Name, Email: in.Email, Role: in.Role, Disabled: in.Disabled, Pages: in.Pages})
	if err != nil {
		m.fail(w, "update user "+strconv.FormatInt(id, 10), err)
		return
	}
	logger.Info("%s: user %d updated by %s", m.Svc.cfg.Product, id, a.Email)
	m.audit(r, a, "user/update", "target", id, "role", u.Role, "disabled", u.Disabled)
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (m Mount) reset(w http.ResponseWriter, r *http.Request, a Actor) {
	id, ok := m.targetID(w, r)
	if !ok {
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if r.ContentLength != 0 && !readJSON(w, r, &in) {
		return
	}
	cred, err := m.Svc.Reset(r.Context(), r, id, in.Password)
	if err != nil {
		m.fail(w, "reset user "+strconv.FormatInt(id, 10), err)
		return
	}
	logger.Info("%s: user %d credentials reset by %s emailed=%t", m.Svc.cfg.Product, id, a.Email, cred.Emailed)
	m.audit(r, a, "user/reset", "target", id, "emailed", cred.Emailed)
	writeJSON(w, http.StatusOK, map[string]any{"credential": cred})
}

func (m Mount) remove(w http.ResponseWriter, r *http.Request, a Actor) {
	id, ok := m.targetID(w, r)
	if !ok {
		return
	}
	if err := m.Svc.Delete(r.Context(), a.ID, id); err != nil {
		m.fail(w, "delete user "+strconv.FormatInt(id, 10), err)
		return
	}
	logger.Info("%s: user %d deleted by %s", m.Svc.cfg.Product, id, a.Email)
	m.audit(r, a, "user/delete", "target", id)
	w.WriteHeader(http.StatusNoContent)
}
