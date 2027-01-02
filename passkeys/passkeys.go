package passkeys

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/authkit"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/redis"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
)

const challengeTTL = 5 * time.Minute

var ErrRejected = errors.New("passkey not recognised")

type Dialect struct {
	Now          string
	RowID        string
	StartedAlt   string
	TimeArgs     bool
	TagStartedAt bool
}

var (
	SQLite      = Dialect{Now: "CURRENT_TIMESTAMP", RowID: "id", StartedAlt: "created_at", TimeArgs: true}
	SQLiteRowID = Dialect{Now: "CURRENT_TIMESTAMP", RowID: "rowid", StartedAlt: "expires_at", TimeArgs: true, TagStartedAt: true}
	MySQL       = Dialect{Now: "NOW()", RowID: "id", StartedAlt: "created_at", TagStartedAt: true}
)

// ChallengeStore keeps the WebAuthn session data between the begin and finish
// calls. Redis is used when no store is set.
type ChallengeStore interface {
	Put(key string, sd *webauthn.SessionData, ttl time.Duration) error
	Take(key string) (*webauthn.SessionData, error)
}

type Service struct {
	Challenges  ChallengeStore
	DB          func() *sql.DB
	DisplayName string
	RPID        string
	Dialect     Dialect
	// Apps are the site's own apps, whose passkeys are accepted too.
	Apps   []App
	Revoke func(ctx context.Context, userID int64, sid string) error
}

type user struct {
	id     int64
	handle []byte
	email  string
	creds  []webauthn.Credential
}

func (s *Service) userHandle(userID int64) ([]byte, error) {
	var h []byte
	if err := s.DB().QueryRow(`SELECT webauthn_id FROM users WHERE id = ?`, userID).Scan(&h); err != nil {
		return nil, fmt.Errorf("read webauthn handle uid=%d: %w", userID, err)
	}
	if len(h) > 0 {
		return h, nil
	}
	h = make([]byte, 32)
	if _, err := rand.Read(h); err != nil {
		return nil, fmt.Errorf("webauthn handle entropy uid=%d: %w", userID, err)
	}
	if _, err := s.DB().Exec(`UPDATE users SET webauthn_id = ? WHERE id = ? AND (webauthn_id IS NULL OR length(webauthn_id) = 0)`, h, userID); err != nil {
		return nil, fmt.Errorf("store webauthn handle uid=%d: %w", userID, err)
	}
	if err := s.DB().QueryRow(`SELECT webauthn_id FROM users WHERE id = ?`, userID).Scan(&h); err != nil {
		return nil, fmt.Errorf("reread webauthn handle uid=%d: %w", userID, err)
	}
	return h, nil
}

func (u *user) WebAuthnID() []byte                         { return u.handle }
func (u *user) WebAuthnName() string                       { return u.email }
func (u *user) WebAuthnDisplayName() string                { return u.email }
func (u *user) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func (s *Service) rpFor(r *http.Request) (*webauthn.WebAuthn, error) {
	host := strings.ToLower(strings.TrimSpace(r.Host))
	if host == "" {
		return nil, errors.New("request has no host")
	}
	id := HostOf(r)
	if s.RPID != "" {
		id = s.RPID
	}
	origins := []string{"https://" + host}
	for _, a := range s.Apps {
		o, err := a.origin()
		if err != nil {
			logger.Error("AUTH passkey_origin %v", err)
			continue
		}
		origins = append(origins, o)
	}
	return webauthn.New(&webauthn.Config{
		RPDisplayName: s.DisplayName,
		RPID:          id,
		RPOrigins:     origins,
	})
}

func (s *Service) loadCredentials(userID int64) ([]webauthn.Credential, error) {
	rows, err := s.DB().Query(`SELECT credential FROM user_passkeys WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, fmt.Errorf("load passkeys uid=%d: %w", userID, err)
	}
	defer rows.Close()
	var out []webauthn.Credential
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan passkey uid=%d: %w", userID, err)
		}
		var c webauthn.Credential
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			logger.Error("AUTH passkey_decode uid=%d err=%v", userID, err)
			continue
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

type redisChallenges struct{}

func (redisChallenges) Put(key string, sd *webauthn.SessionData, ttl time.Duration) error {
	if redis.Client() == nil {
		return errors.New("redis is not available")
	}
	raw, err := json.Marshal(sd)
	if err != nil {
		return err
	}
	return redis.Client().Set(context.Background(), redis.Key(key), raw, ttl).Err()
}

func (redisChallenges) Take(key string) (*webauthn.SessionData, error) {
	if redis.Client() == nil {
		return nil, errors.New("redis is not available")
	}
	raw, err := redis.Client().GetDel(context.Background(), redis.Key(key)).Bytes()
	if err != nil {
		return nil, fmt.Errorf("challenge missing or expired: %w", err)
	}
	var sd webauthn.SessionData
	if err := json.Unmarshal(raw, &sd); err != nil {
		return nil, err
	}
	return &sd, nil
}

func (s *Service) store() ChallengeStore {
	if s.Challenges != nil {
		return s.Challenges
	}
	return redisChallenges{}
}

func (s *Service) putChallenge(key string, sd *webauthn.SessionData) error {
	return s.store().Put(key, sd, challengeTTL)
}

func (s *Service) takeChallenge(key string) (*webauthn.SessionData, error) {
	return s.store().Take(key)
}

func credKey(id []byte) string { return base64.RawURLEncoding.EncodeToString(id) }

func (s *Service) newUser(id int64, email string, creds []webauthn.Credential) (*user, error) {
	h, err := s.userHandle(id)
	if err != nil {
		return nil, err
	}
	return &user{id: id, handle: h, email: email, creds: creds}, nil
}

// registrationAlgorithms lists what a new passkey may use, best first. The
// post-quantum ML-DSA comes first. ES256 (P-256) is last and is the only curve
// left: most phones and security keys can make nothing else. Passkeys that
// already exist keep working whatever they use.
func registrationAlgorithms() []protocol.CredentialParameter {
	algs := []webauthncose.COSEAlgorithmIdentifier{
		webauthncose.AlgMLDSA87, webauthncose.AlgMLDSA65, webauthncose.AlgMLDSA44,
		webauthncose.AlgRS256, webauthncose.AlgES256,
	}
	out := make([]protocol.CredentialParameter, len(algs))
	for i, a := range algs {
		out[i] = protocol.CredentialParameter{Type: protocol.PublicKeyCredentialType, Algorithm: a}
	}
	return out
}

func (s *Service) BeginRegistration(r *http.Request, userID int64, email string) (*protocol.CredentialCreation, error) {
	wa, err := s.rpFor(r)
	if err != nil {
		return nil, err
	}
	creds, err := s.loadCredentials(userID)
	if err != nil {
		return nil, err
	}
	excl := make([]protocol.CredentialDescriptor, 0, len(creds))
	for _, c := range creds {
		excl = append(excl, c.Descriptor())
	}
	rk := true
	u, err := s.newUser(userID, email, creds)
	if err != nil {
		return nil, err
	}
	creation, sd, err := wa.BeginRegistration(u,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			RequireResidentKey: &rk,
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			UserVerification:   protocol.VerificationRequired,
		}),
		webauthn.WithCredentialParameters(registrationAlgorithms()),
		webauthn.WithExclusions(excl))
	if err != nil {
		return nil, fmt.Errorf("begin registration uid=%d: %w", userID, err)
	}
	if err := s.putChallenge(fmt.Sprintf("passkey:reg:%d", userID), sd); err != nil {
		return nil, fmt.Errorf("store registration challenge uid=%d: %w", userID, err)
	}
	return creation, nil
}

func (s *Service) FinishRegistration(r *http.Request, userID int64, email, name string) error {
	wa, err := s.rpFor(r)
	if err != nil {
		return err
	}
	sd, err := s.takeChallenge(fmt.Sprintf("passkey:reg:%d", userID))
	if err != nil {
		return err
	}
	creds, err := s.loadCredentials(userID)
	if err != nil {
		return err
	}
	u, err := s.newUser(userID, email, creds)
	if err != nil {
		return err
	}
	cred, err := wa.FinishRegistration(u, *sd, r)
	if err != nil {
		return fmt.Errorf("finish registration uid=%d: %w", userID, err)
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		return fmt.Errorf("encode passkey uid=%d: %w", userID, err)
	}
	name = strings.TrimSpace(name)
	if len(name) > 80 {
		name = name[:80]
	}
	if _, err := s.DB().Exec(`INSERT INTO user_passkeys (user_id, name, cred_id, credential) VALUES (?, ?, ?, ?)`,
		userID, name, credKey(cred.ID), string(raw)); err != nil {
		return fmt.Errorf("store passkey uid=%d: %w", userID, err)
	}
	return nil
}

func (s *Service) BeginLogin(r *http.Request) (*protocol.CredentialAssertion, string, error) {
	wa, err := s.rpFor(r)
	if err != nil {
		return nil, "", err
	}
	assertion, sd, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, "", fmt.Errorf("begin passkey login: %w", err)
	}
	token := uuid.NewString()
	if err := s.putChallenge("passkey:login:"+token, sd); err != nil {
		return nil, "", fmt.Errorf("store login challenge: %w", err)
	}
	return assertion, token, nil
}

func (s *Service) FinishLogin(r *http.Request, token string) (int64, error) {
	wa, err := s.rpFor(r)
	if err != nil {
		return 0, err
	}
	sd, err := s.takeChallenge("passkey:login:" + token)
	if err != nil {
		return 0, err
	}
	var found *user
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		var uid int64
		var email string
		err := s.DB().QueryRow(`SELECT u.id, u.email FROM user_passkeys p JOIN users u ON u.id = p.user_id WHERE p.cred_id = ?`, credKey(rawID)).Scan(&uid, &email)
		if err != nil {
			logger.Warn("AUTH passkey_cred_unknown cred=%s err=%v", credKey(rawID), err)
			return nil, ErrRejected
		}
		stored, err := s.userHandle(uid)
		if err != nil {
			return nil, err
		}
		if !hmac.Equal(userHandle, stored) {
			logger.Warn("AUTH passkey_handle_mismatch uid=%d presented_len=%d stored_len=%d", uid, len(userHandle), len(stored))
			return nil, ErrRejected
		}
		creds, err := s.loadCredentials(uid)
		if err != nil {
			return nil, err
		}
		u, err := s.newUser(uid, email, creds)
		if err != nil {
			return nil, err
		}
		found = u
		return found, nil
	}
	_, cred, err := wa.FinishPasskeyLogin(handler, *sd, r)
	if err != nil || found == nil {
		return 0, fmt.Errorf("finish passkey login: %w", errors.Join(ErrRejected, err))
	}
	if cred.Authenticator.CloneWarning {
		return found.id, fmt.Errorf("passkey clone warning uid=%d: %w", found.id, ErrRejected)
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		return 0, fmt.Errorf("encode passkey uid=%d: %w", found.id, err)
	}
	if _, err := s.DB().Exec(`UPDATE user_passkeys SET credential = ?, last_used_at = `+s.Dialect.Now+` WHERE user_id = ? AND cred_id = ?`,
		string(raw), found.id, credKey(cred.ID)); err != nil {
		return 0, fmt.Errorf("update passkey use uid=%d: %w", found.id, err)
	}
	return found.id, nil
}

type Info struct {
	ID         int64
	Name       string
	CreatedAt  time.Time
	LastUsedAt sql.NullTime
	Host       string
	Stale      bool
}

// HostOf returns the lower-case host of a request without its port, which is
// the RP ID passkeys registered through this request are bound to.
func HostOf(r *http.Request) string {
	host := strings.ToLower(strings.TrimSpace(r.Host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

// credentialHost reads the host a stored passkey was registered on from the
// origin recorded in its client data. It returns "" when the credential does
// not carry one, and such a passkey is treated as usable.
func credentialHost(raw string) string {
	var c struct {
		Attestation struct {
			ClientDataJSON []byte `json:"clientDataJSON"`
		} `json:"attestation"`
	}
	if err := json.Unmarshal([]byte(raw), &c); err != nil || len(c.Attestation.ClientDataJSON) == 0 {
		return ""
	}
	var cd struct {
		Origin string `json:"origin"`
	}
	if err := json.Unmarshal(c.Attestation.ClientDataJSON, &cd); err != nil || cd.Origin == "" {
		return ""
	}
	h := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(cd.Origin, "https://"), "http://"))
	if i := strings.Index(h, "/"); i >= 0 {
		h = h[:i]
	}
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	return h
}

// CredentialHost returns the host a stored passkey was registered on, or "".
func CredentialHost(raw string) string { return credentialHost(raw) }

// CredentialUsable reports whether a stored passkey works on host.
func CredentialUsable(raw, host string) bool { return usableOn(credentialHost(raw), host) }

func usableOn(credHost, host string) bool { return credHost == "" || host == "" || credHost == host }

// UsableCount reports how many of the account's passkeys work on host. Passkeys
// registered on another hostname stay in the list but cannot sign in here, so
// callers that decide whether passkeys are enabled must use this, not Has.
func (s *Service) UsableCount(userID int64, host string) (int, error) {
	return CountUsable(s.DB(), userID, host)
}

// CountUsable is UsableCount for callers that hold only a database handle.
func CountUsable(db *sql.DB, userID int64, host string) (int, error) {
	rows, err := db.Query(`SELECT credential FROM user_passkeys WHERE user_id = ?`, userID)
	if err != nil {
		return 0, fmt.Errorf("count usable passkeys uid=%d host=%s: %w", userID, host, err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return 0, fmt.Errorf("scan passkey uid=%d: %w", userID, err)
		}
		if usableOn(credentialHost(raw), host) {
			n++
		}
	}
	return n, rows.Err()
}

// HasUsable is UsableCount > 0.
func (s *Service) HasUsable(userID int64, host string) (bool, error) {
	n, err := s.UsableCount(userID, host)
	return n > 0, err
}

// ListFor is List with each passkey's registration host and whether it is
// stale on host.
func (s *Service) ListFor(userID int64, host string) ([]Info, error) {
	rows, err := s.DB().Query(`SELECT id, name, created_at, last_used_at, credential FROM user_passkeys WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, fmt.Errorf("list passkeys uid=%d: %w", userID, err)
	}
	defer rows.Close()
	var out []Info
	for rows.Next() {
		var p Info
		var raw string
		if err := rows.Scan(&p.ID, &p.Name, &p.CreatedAt, &p.LastUsedAt, &raw); err != nil {
			return nil, fmt.Errorf("scan passkey uid=%d: %w", userID, err)
		}
		p.Host = credentialHost(raw)
		p.Stale = !usableOn(p.Host, host)
		out = append(out, p)
	}
	return out, rows.Err()
}

// Has reports whether the account has at least one passkey registered.
func (s *Service) Has(userID int64) (bool, error) {
	var n int
	if err := s.DB().QueryRow(`SELECT COUNT(*) FROM user_passkeys WHERE user_id = ?`, userID).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Service) List(userID int64) ([]Info, error) {
	rows, err := s.DB().Query(`SELECT id, name, created_at, last_used_at FROM user_passkeys WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, fmt.Errorf("list passkeys uid=%d: %w", userID, err)
	}
	defer rows.Close()
	var out []Info
	for rows.Next() {
		var p Info
		if err := rows.Scan(&p.ID, &p.Name, &p.CreatedAt, &p.LastUsedAt); err != nil {
			return nil, fmt.Errorf("scan passkey uid=%d: %w", userID, err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Service) Delete(userID, id int64) error {
	res, err := s.DB().Exec(`DELETE FROM user_passkeys WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return fmt.Errorf("delete passkey id=%d uid=%d: %w", id, userID, err)
	}
	n, rowsErr := res.RowsAffected()
	if rowsErr != nil {
		return fmt.Errorf("delete passkey id=%d uid=%d rows affected: %w", id, userID, rowsErr)
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func hashRefresh(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

func (s *Service) TagSession(refreshToken, location, userAgent string) {
	if label := authkit.DeviceLabel(userAgent); label != "" {
		userAgent = label
	}
	if len(userAgent) > 255 {
		userAgent = userAgent[:255]
	}
	q := `UPDATE refresh_tokens SET location = ?, user_agent = ?`
	if s.Dialect.TagStartedAt {
		q += `, started_at = ` + s.Dialect.Now
	}
	q += ` WHERE token_hash = ?`
	if _, err := s.DB().Exec(q, location, userAgent, hashRefresh(refreshToken)); err != nil {
		logger.Error("AUTH tag_session_failed err=%v", err)
	}
}

var dbTimeLayouts = []string{"2006-01-02 15:04:05.999999999 -0700 MST", time.RFC3339Nano, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05"}

func dbTime(v any) (time.Time, error) {
	switch t := v.(type) {
	case time.Time:
		return t, nil
	case int64:
		return time.Unix(t, 0).UTC(), nil
	case []byte:
		return dbTime(string(t))
	case string:
		for _, l := range dbTimeLayouts {
			if at, err := time.Parse(l, t); err == nil {
				return at, nil
			}
		}
		return time.Time{}, fmt.Errorf("unrecognised time %q", t)
	}
	return time.Time{}, fmt.Errorf("unsupported time value of type %T", v)
}

type SessionInfo struct {
	ID        int64
	Location  string
	UserAgent string
	StartedAt time.Time
	Current   bool
}

func (s *Service) ListSessions(userID int64, currentRefresh string) ([]SessionInfo, error) {
	cur := ""
	if currentRefresh != "" {
		cur = hashRefresh(currentRefresh)
	}
	started := "COALESCE(started_at, " + s.Dialect.StartedAlt + ")"
	where := `user_id = ? AND superseded_at IS NULL AND expires_at > ` + s.Dialect.Now
	args := []any{cur, userID}
	if s.Dialect.TimeArgs {
		where = `user_id = ? AND expires_at > ? AND superseded_at IS NULL`
		args = append(args, time.Now().UTC())
	}
	rows, err := s.DB().Query(`SELECT `+s.Dialect.RowID+`, location, user_agent, `+started+`, token_hash = ?
		FROM refresh_tokens
		WHERE `+where+`
		ORDER BY `+started+` DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("list sessions uid=%d: %w", userID, err)
	}
	defer rows.Close()
	var out []SessionInfo
	for rows.Next() {
		var si SessionInfo
		var started any
		if err := rows.Scan(&si.ID, &si.Location, &si.UserAgent, &started, &si.Current); err != nil {
			return nil, fmt.Errorf("scan session uid=%d: %w", userID, err)
		}
		at, err := dbTime(started)
		if err != nil {
			return nil, fmt.Errorf("session uid=%d id=%d started_at: %w", userID, si.ID, err)
		}
		si.StartedAt = at
		out = append(out, si)
	}
	return out, rows.Err()
}

func (s *Service) RevokeSession(userID, id int64) error {
	var sid string
	if err := s.DB().QueryRow(`SELECT sid FROM refresh_tokens WHERE `+s.Dialect.RowID+` = ? AND user_id = ?`, id, userID).Scan(&sid); err != nil {
		return err
	}
	if sid == "" {
		if _, err := s.DB().Exec(`DELETE FROM refresh_tokens WHERE `+s.Dialect.RowID+` = ? AND user_id = ?`, id, userID); err != nil {
			return fmt.Errorf("revoke session id=%d uid=%d: %w", id, userID, err)
		}
		return nil
	}
	if err := s.Revoke(context.Background(), userID, sid); err != nil {
		logger.Error("RevokeSession failed id=%d uid=%d err=%v", id, userID, err)
		return err
	}
	return nil
}

func (si SessionInfo) Device() string { return si.UserAgent }
