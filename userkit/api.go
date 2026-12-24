package userkit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/CarlSinclair/csuit-libs/validate"
	"net/http"
	"strconv"

	"github.com/CarlSinclair/csuit-libs/auditlog"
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
	mux.HandleFunc("POST /{$}", m.guard(m.handleCreate))
	mux.HandleFunc("PATCH /{id}", m.guard(m.handleUpdate))
	mux.HandleFunc("POST /{id}/reset", m.guard(m.handleReset))
	mux.HandleFunc("DELETE /{id}", m.guard(m.handleRemove))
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
	writeJSON(w, http.StatusOK, map[string]any{"roles": roles, "defaultRole": c.DefaultRole, "pages": pages, "defaultPages": c.DefaultPages, "hasName": c.HasName, "canDisable": c.CanDisable, "minPassword": validate.MinPasswordLen, "self": a.ID})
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

func (m Mount) refused(what string, err error) *Error {
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Code: "internal", Status: http.StatusInternalServerError, Err: err}
	}
	if e.Status >= 500 {
		logger.Error("%s: %s failed: %v", m.Svc.cfg.Product, what, e)
		return e
	}
	logger.Warn("%s: %s refused: %s", m.Svc.cfg.Product, what, e.Code)
	return e
}

// Observe reports a user about to be changed to the audit trail of the request.
// id is read again once the change is made, so it may point at the id of a user
// still to be created.
func (s *Service) Observe(r *http.Request, id *int64) {
	auditlog.Observe(r, s.cfg.Product+" user", func(ctx context.Context) (map[string]any, error) {
		if *id == 0 {
			return nil, nil
		}
		u, err := s.cfg.Store.Get(ctx, *id)
		if errors.Is(err, ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		out := map[string]any{"name": u.Name, "email": u.Email, "role": u.Role, "disabled": u.Disabled, "pages": u.Pages}
		for k, v := range u.Extra {
			out[k] = v
		}
		return out, nil
	})
}

func (m Mount) create(r *http.Request, a Actor, n NewUser) (User, Credential, error) {
	var id int64
	m.Svc.Observe(r, &id)
	u, cred, err := m.Svc.Create(r.Context(), r, n)
	if err != nil {
		return u, cred, m.refused("create user "+n.Email, err)
	}
	id = u.ID
	logger.Info("%s: user %q created by %s with role %s", m.Svc.cfg.Product, u.Email, a.Email, u.Role)
	m.audit(r, a, "user/create", "target", u.ID, "email", u.Email, "role", u.Role)
	return u, cred, nil
}

func (m Mount) update(r *http.Request, a Actor, id int64, p Patch) (User, error) {
	m.Svc.Observe(r, &id)
	u, err := m.Svc.Update(r.Context(), a.ID, id, p)
	if err != nil {
		return u, m.refused("update user "+strconv.FormatInt(id, 10), err)
	}
	logger.Info("%s: user %d updated by %s", m.Svc.cfg.Product, id, a.Email)
	m.audit(r, a, "user/update", "target", id, "email", u.Email, "role", u.Role, "disabled", u.Disabled)
	return u, nil
}

func (m Mount) reset(r *http.Request, a Actor, id int64, password string) (Credential, error) {
	cred, err := m.Svc.Reset(r.Context(), r, id, password)
	if err != nil {
		return cred, m.refused("reset user "+strconv.FormatInt(id, 10), err)
	}
	logger.Info("%s: user %d credentials reset by %s emailed=%t", m.Svc.cfg.Product, id, a.Email, cred.Emailed)
	m.audit(r, a, "user/reset", "target", id, "emailed", cred.Emailed)
	return cred, nil
}

func (m Mount) remove(r *http.Request, a Actor, id int64) error {
	m.Svc.Observe(r, &id)
	if err := m.Svc.Delete(r.Context(), a.ID, id); err != nil {
		return m.refused("delete user "+strconv.FormatInt(id, 10), err)
	}
	logger.Info("%s: user %d deleted by %s", m.Svc.cfg.Product, id, a.Email)
	m.audit(r, a, "user/delete", "target", id)
	return nil
}

func (m Mount) reply(w http.ResponseWriter, err error) {
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Code: "internal", Status: http.StatusInternalServerError}
	}
	code := e.Code
	if e.Status >= 500 {
		code = "internal"
	}
	writeJSON(w, e.Status, map[string]any{"error": map[string]any{"code": code, "status": e.Status}})
}

func (m Mount) handleCreate(w http.ResponseWriter, r *http.Request, a Actor) {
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
	u, cred, err := m.create(r, a, NewUser{Name: in.Name, Email: in.Email, Role: in.Role, Password: in.Password, Pages: in.Pages})
	if err != nil {
		m.reply(w, err)
		return
	}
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

func (m Mount) handleUpdate(w http.ResponseWriter, r *http.Request, a Actor) {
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
	u, err := m.update(r, a, id, Patch{Name: in.Name, Email: in.Email, Role: in.Role, Disabled: in.Disabled, Pages: in.Pages})
	if err != nil {
		m.reply(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (m Mount) handleReset(w http.ResponseWriter, r *http.Request, a Actor) {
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
	cred, err := m.reset(r, a, id, in.Password)
	if err != nil {
		m.reply(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"credential": cred})
}

func (m Mount) handleRemove(w http.ResponseWriter, r *http.Request, a Actor) {
	id, ok := m.targetID(w, r)
	if !ok {
		return
	}
	if err := m.remove(r, a, id); err != nil {
		m.reply(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
