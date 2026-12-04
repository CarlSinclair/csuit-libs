package userkit

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"
)

type User struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name,omitempty"`
	Email    string         `json:"email"`
	Role     string         `json:"role"`
	Disabled bool           `json:"disabled"`
	Pages    []string       `json:"pages,omitempty"`
	Created  int64          `json:"created,omitempty"`
	Extra    map[string]any `json:"extra,omitempty"`
}

type Role struct {
	Name  string
	Admin bool
}

type Page struct {
	Key string
}

type NewUser struct {
	Name     string
	Email    string
	Role     string
	Password string
	Pages    []string
}

type Patch struct {
	Name     *string
	Email    *string
	Role     *string
	Disabled *bool
	Pages    *[]string
}

type Credential struct {
	Link    string `json:"link,omitempty"`
	Emailed bool   `json:"emailed"`
}

type ListQuery struct {
	Page    int
	PerPage int
	Query   string
}

type Store interface {
	List(ctx context.Context, q ListQuery) ([]User, int, error)
	Get(ctx context.Context, id int64) (User, error)
	Create(ctx context.Context, r *http.Request, n NewUser) (User, Credential, error)
	Update(ctx context.Context, id int64, p Patch) error
	Reset(ctx context.Context, r *http.Request, id int64, password string) (Credential, error)
	Delete(ctx context.Context, id int64) error
	CountAdmins(ctx context.Context, excludeID int64) (int, error)
}

type Config struct {
	Product       string
	Roles         []Role
	DefaultRole   string
	Pages         []Page
	DefaultPages  []string
	PasswordMode  bool
	HasName       bool
	CanDisable    bool
	MinPassword   int
	Store         Store
	LimitReached  func(ctx context.Context) bool
	ValidPassword func(pw string) error
	Audit         func(r *http.Request, actorID int64, action string, kv ...any)
	AfterChange   func(ctx context.Context, id int64) error
}

var (
	ErrNotFound  = errors.New("userkit: user not found")
	ErrEmailUsed = errors.New("userkit: email already used")
)

type Error struct {
	Code   string
	Status int
	Err    error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Err.Error()
	}
	return e.Code
}

func (e *Error) Unwrap() error { return e.Err }

func fail(code string, status int) *Error { return &Error{Code: code, Status: status} }

type Service struct {
	cfg Config
}

func New(cfg Config) *Service {
	if cfg.MinPassword <= 0 {
		cfg.MinPassword = 10
	}
	if cfg.DefaultRole == "" && len(cfg.Roles) > 0 {
		cfg.DefaultRole = cfg.Roles[len(cfg.Roles)-1].Name
	}
	return &Service{cfg: cfg}
}

func (s *Service) Config() Config { return s.cfg }

func (s *Service) roleOK(name string) bool {
	for _, r := range s.cfg.Roles {
		if r.Name == name {
			return true
		}
	}
	return false
}

func (s *Service) isAdminRole(name string) bool {
	for _, r := range s.cfg.Roles {
		if r.Name == name {
			return r.Admin
		}
	}
	return false
}

func (s *Service) cleanPages(in []string) ([]string, *Error) {
	if len(s.cfg.Pages) == 0 {
		return nil, nil
	}
	allowed := map[string]bool{}
	for _, p := range s.cfg.Pages {
		allowed[p.Key] = true
	}
	seen := map[string]bool{}
	out := []string{}
	for _, k := range in {
		k = strings.TrimSpace(k)
		if !allowed[k] {
			return nil, fail("invalid_pages", http.StatusBadRequest)
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out, nil
}

func NormalizeEmail(raw string) (string, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	a, err := mail.ParseAddress(raw)
	if err != nil || a.Address != raw || !strings.Contains(raw[strings.LastIndex(raw, "@"):], ".") {
		return "", errors.New("invalid email")
	}
	return raw, nil
}

func (s *Service) checkPassword(pw string) *Error {
	if s.cfg.ValidPassword != nil {
		if err := s.cfg.ValidPassword(pw); err != nil {
			return &Error{Code: "weak_password", Status: http.StatusBadRequest, Err: err}
		}
		return nil
	}
	if len(pw) < s.cfg.MinPassword {
		return fail("weak_password", http.StatusBadRequest)
	}
	return nil
}

func (s *Service) List(ctx context.Context, q ListQuery) ([]User, int, error) {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PerPage < 1 || q.PerPage > 200 {
		q.PerPage = 50
	}
	return s.cfg.Store.List(ctx, q)
}

func (s *Service) Create(ctx context.Context, r *http.Request, n NewUser) (User, Credential, error) {
	var zero Credential
	email, err := NormalizeEmail(n.Email)
	if err != nil {
		return User{}, zero, fail("invalid_email", http.StatusBadRequest)
	}
	n.Email = email
	n.Name = strings.TrimSpace(n.Name)
	if !s.cfg.HasName {
		n.Name = ""
	}
	if n.Role == "" {
		n.Role = s.cfg.DefaultRole
	}
	if !s.roleOK(n.Role) {
		return User{}, zero, fail("invalid_role", http.StatusBadRequest)
	}
	if s.cfg.PasswordMode {
		if e := s.checkPassword(n.Password); e != nil {
			return User{}, zero, e
		}
	} else {
		n.Password = ""
	}
	if len(s.cfg.Pages) > 0 {
		in := n.Pages
		if in == nil {
			in = s.cfg.DefaultPages
		}
		pages, e := s.cleanPages(in)
		if e != nil {
			return User{}, zero, e
		}
		n.Pages = pages
	} else {
		n.Pages = nil
	}
	if s.cfg.LimitReached != nil && s.cfg.LimitReached(ctx) {
		return User{}, zero, fail("limit_reached", http.StatusForbidden)
	}
	u, cred, err := s.cfg.Store.Create(ctx, r, n)
	if err != nil {
		if errors.Is(err, ErrEmailUsed) {
			return User{}, zero, fail("email_taken", http.StatusConflict)
		}
		return User{}, zero, &Error{Code: "internal", Status: http.StatusInternalServerError, Err: err}
	}
	return u, cred, nil
}

func (s *Service) demotesLastAdmin(ctx context.Context, cur User, newRole string, disabling bool) *Error {
	if !s.isAdminRole(cur.Role) || cur.Disabled {
		return nil
	}
	if s.isAdminRole(newRole) && !disabling {
		return nil
	}
	others, err := s.cfg.Store.CountAdmins(ctx, cur.ID)
	if err != nil {
		return &Error{Code: "internal", Status: http.StatusInternalServerError, Err: err}
	}
	if others == 0 {
		return fail("last_admin", http.StatusConflict)
	}
	return nil
}

func (s *Service) Update(ctx context.Context, actorID, id int64, p Patch) (User, error) {
	cur, err := s.cfg.Store.Get(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return User{}, fail("not_found", http.StatusNotFound)
		}
		return User{}, &Error{Code: "internal", Status: http.StatusInternalServerError, Err: err}
	}
	if p.Name != nil {
		v := strings.TrimSpace(*p.Name)
		p.Name = &v
	}
	if p.Email != nil {
		em, err := NormalizeEmail(*p.Email)
		if err != nil {
			return User{}, fail("invalid_email", http.StatusBadRequest)
		}
		p.Email = &em
	}
	newRole := cur.Role
	if p.Role != nil {
		if !s.roleOK(*p.Role) {
			return User{}, fail("invalid_role", http.StatusBadRequest)
		}
		newRole = *p.Role
	}
	if !s.cfg.CanDisable {
		p.Disabled = nil
	}
	if !s.cfg.HasName {
		p.Name = nil
	}
	disabling := p.Disabled != nil && *p.Disabled && !cur.Disabled
	if id == actorID && disabling {
		return User{}, fail("self_disable", http.StatusConflict)
	}
	if id == actorID && p.Role != nil && s.isAdminRole(cur.Role) && !s.isAdminRole(newRole) {
		return User{}, fail("self_demote", http.StatusConflict)
	}
	if p.Role != nil || disabling {
		if e := s.demotesLastAdmin(ctx, cur, newRole, disabling); e != nil {
			return User{}, e
		}
	}
	if p.Pages != nil {
		pages, e := s.cleanPages(*p.Pages)
		if e != nil {
			return User{}, e
		}
		p.Pages = &pages
	}
	if err := s.cfg.Store.Update(ctx, id, p); err != nil {
		if errors.Is(err, ErrEmailUsed) {
			return User{}, fail("email_taken", http.StatusConflict)
		}
		if errors.Is(err, ErrNotFound) {
			return User{}, fail("not_found", http.StatusNotFound)
		}
		return User{}, &Error{Code: "internal", Status: http.StatusInternalServerError, Err: err}
	}
	if s.cfg.AfterChange != nil {
		if err := s.cfg.AfterChange(ctx, id); err != nil {
			return User{}, &Error{Code: "session_revoke_failed", Status: http.StatusInternalServerError, Err: err}
		}
	}
	out, err := s.cfg.Store.Get(ctx, id)
	if err != nil {
		return User{}, &Error{Code: "internal", Status: http.StatusInternalServerError, Err: err}
	}
	return out, nil
}

func (s *Service) Reset(ctx context.Context, r *http.Request, id int64, password string) (Credential, error) {
	if _, err := s.cfg.Store.Get(ctx, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return Credential{}, fail("not_found", http.StatusNotFound)
		}
		return Credential{}, &Error{Code: "internal", Status: http.StatusInternalServerError, Err: err}
	}
	if s.cfg.PasswordMode {
		if e := s.checkPassword(password); e != nil {
			return Credential{}, e
		}
	} else {
		password = ""
	}
	cred, err := s.cfg.Store.Reset(ctx, r, id, password)
	if err != nil {
		return Credential{}, &Error{Code: "internal", Status: http.StatusInternalServerError, Err: err}
	}
	if s.cfg.AfterChange != nil {
		if err := s.cfg.AfterChange(ctx, id); err != nil {
			return Credential{}, &Error{Code: "session_revoke_failed", Status: http.StatusInternalServerError, Err: err}
		}
	}
	return cred, nil
}

func (s *Service) Delete(ctx context.Context, actorID, id int64) error {
	if id == actorID {
		return fail("self_delete", http.StatusConflict)
	}
	cur, err := s.cfg.Store.Get(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return fail("not_found", http.StatusNotFound)
		}
		return &Error{Code: "internal", Status: http.StatusInternalServerError, Err: err}
	}
	if e := s.demotesLastAdmin(ctx, cur, "", true); e != nil {
		return e
	}
	if err := s.cfg.Store.Delete(ctx, id); err != nil {
		return &Error{Code: "internal", Status: http.StatusInternalServerError, Err: err}
	}
	return nil
}
