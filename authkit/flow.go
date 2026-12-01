package authkit

import (
	"bytes"
	"context"
	"crypto/hmac"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/redis"
	"github.com/CarlSinclair/csuit-libs/session"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	AccessTokenDuration  = 15 * time.Minute
	RefreshTokenDuration = 24 * time.Hour
	MaxRefreshDuration   = 365 * 24 * time.Hour
)

var StayOptions = []struct {
	Key string
	TTL time.Duration
}{
	{"1d", 24 * time.Hour},
	{"7d", 7 * 24 * time.Hour},
	{"30d", 30 * 24 * time.Hour},
	{"90d", 90 * 24 * time.Hour},
	{"365d", 365 * 24 * time.Hour},
}

func ParseStay(key string) (time.Duration, bool) {
	for _, o := range StayOptions {
		if o.Key == key {
			return o.TTL, true
		}
	}
	return RefreshTokenDuration, false
}

func StayKey(ttl time.Duration) string {
	for _, o := range StayOptions {
		if o.TTL == ttl {
			return o.Key
		}
	}
	return StayOptions[0].Key
}

type Service struct {
	DB                  func() *sql.DB
	Secret              func() string
	Sessions            *session.Manager
	RecoveryCodeColumn  string
	RecoveryCodeUsedAt  bool
	RedisConfigured     func() bool
	ErrRedisUnavailable error
}

func (s *Service) recoveryColumn() string {
	if s.RecoveryCodeColumn != "" {
		return s.RecoveryCodeColumn
	}
	return "code"
}

type TokenPair struct {
	AccessToken    string    `json:"accessToken"`
	RefreshToken   string    `json:"refreshToken"`
	RefreshExpires time.Time `json:"-"`
}

func isSQLiteBusy(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "sqlite_busy") ||
		strings.Contains(s, "database is locked") ||
		strings.Contains(s, "sqlite busy")
}

func (s *Service) GenerateTokenPair(userID int64) (*TokenPair, error) {
	return s.GenerateTokenPairFor(userID, RefreshTokenDuration)
}

func (s *Service) GenerateTokenPairFor(userID int64, ttl time.Duration) (*TokenPair, error) {
	if !s.RedisConfigured() {
		logger.Error("AUTH refusing to issue tokens: %v", s.ErrRedisUnavailable)
		return nil, s.ErrRedisUnavailable
	}
	sid := uuid.NewString()
	minted, err := s.MintRefreshFor(userID, sid, "", ttl)
	if err != nil {
		return nil, err
	}
	accessTokenString, err := s.GenerateAccessToken(userID, sid)
	if err != nil {
		return nil, err
	}

	var lastErr error
	backoffs := []time.Duration{25 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond, 500 * time.Millisecond, time.Second}
	for i := 0; i <= len(backoffs); i++ {
		_, lastErr = s.DB().Exec(
			"INSERT INTO refresh_tokens (user_id, token_hash, expires_at, sid, started_at) VALUES (?, ?, ?, ?, ?)",
			userID, minted.Hash, minted.Expires.UTC(), sid, time.Now().UTC(),
		)
		if lastErr == nil || !isSQLiteBusy(lastErr) || i == len(backoffs) {
			break
		}
		time.Sleep(backoffs[i])
	}
	if lastErr != nil {
		logger.Error("AUTH store_refresh_token_fail uid=%d hash_prefix=%s err=%v", userID, minted.Hash[:12], lastErr)
		return nil, fmt.Errorf("could not store refresh token: %w", lastErr)
	}
	s.Sessions.Touch(context.Background(), userID, sid)

	return &TokenPair{AccessToken: accessTokenString, RefreshToken: minted.Token, RefreshExpires: minted.Expires}, nil
}

func (s *Service) MintRefresh(userID int64, sid, device string) (session.Minted, error) {
	return s.MintRefreshFor(userID, sid, device, RefreshTokenDuration)
}

func (s *Service) MintRefreshFor(userID int64, sid, device string, ttl time.Duration) (session.Minted, error) {
	if ttl <= 0 || ttl > MaxRefreshDuration {
		ttl = RefreshTokenDuration
	}
	exp := time.Now().Add(ttl)
	claims := jwt.MapClaims{
		"dur":     int64(ttl.Seconds()),
		"user_id": userID,
		"sid":     sid,
		"jti":     uuid.NewString(),
		"exp":     exp.Unix(),
		"iat":     time.Now().Unix(),
		"scope":   "refresh",
	}
	if device != "" {
		claims["ua"] = device
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(s.Secret()))
	if err != nil {
		return session.Minted{}, err
	}
	return session.Minted{Token: signed, Hash: HashToken(signed), Expires: exp}, nil
}

func RefreshTokenTTL(t *jwt.Token) time.Duration {
	if t == nil {
		return RefreshTokenDuration
	}
	c, ok := t.Claims.(jwt.MapClaims)
	if !ok {
		return RefreshTokenDuration
	}
	secs, _ := c["dur"].(float64)
	ttl := time.Duration(secs) * time.Second
	if ttl <= 0 || ttl > MaxRefreshDuration {
		return RefreshTokenDuration
	}
	return ttl
}

func RefreshTokenDevice(t *jwt.Token) string {
	if t == nil {
		return ""
	}
	c, ok := t.Claims.(jwt.MapClaims)
	if !ok {
		return ""
	}
	ua, _ := c["ua"].(string)
	return ua
}

func (s *Service) GenerateAccessToken(userID int64, sid string) (string, error) {
	jti := uuid.New().String()
	accessClaims := jwt.MapClaims{
		"user_id": userID,
		"exp":     time.Now().Add(AccessTokenDuration).Unix(),
		"iat":     time.Now().Unix(),
		"jti":     jti,
		"scope":   "access",
	}
	if sid != "" {
		accessClaims["sid"] = sid
	}
	accessToken := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims)
	return accessToken.SignedString([]byte(s.Secret()))
}
func (s *Service) GenerateTemp2FAToken(userID int64) (string, error) {
	return New2FAPendingToken(s.Secret(), userID, 5*time.Minute)
}
func (s *Service) ValidateTemp2FAToken(tokenString string) (int64, error) {
	uid, err := Parse2FAPendingToken(s.Secret(), tokenString)
	return uid, err
}

func GetJTIFromToken(tokenString string) (string, error) {
	token, _, err := new(jwt.Parser).ParseUnverified(tokenString, jwt.MapClaims{})
	if err != nil {
		return "", fmt.Errorf("failed to parse token: %w", err)
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return "", errors.New("invalid token claims")
	}
	jti, ok := claims["jti"].(string)
	if !ok {
		return "", errors.New("jti claim not found or not a string")
	}
	return jti, nil
}

// HashToken is the stored form of an emailed one-time token.
// GenerateMagicToken returns a one-time token and its expiry, or an error if
// the system random source fails (a predictable token is never issued).
func GenerateMagicToken() (string, time.Time, error) {
	return NewMagicToken(5 * time.Minute)
}

func (s *Service) VerifyAndConsumeRecoveryCode(userID int64, code string) bool {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return false
	}
	set := "used = 1"
	if s.RecoveryCodeUsedAt {
		set += ", used_at = CURRENT_TIMESTAMP"
	}
	res, err := s.DB().Exec("UPDATE recovery_codes SET "+set+" WHERE user_id = ? AND "+s.recoveryColumn()+" = ? AND used = 0", userID, HashToken(code))
	if err != nil {
		logger.Error("VerifyAndConsumeRecoveryCode: update failed uid=%d err=%v", userID, err)
		return false
	}
	rows, err := res.RowsAffected()
	if err != nil {
		logger.Error("VerifyAndConsumeRecoveryCode: rows_affected failed uid=%d err=%v", userID, err)
		return false
	}
	return rows > 0
}

// ClaimTOTPStep records a TOTP time step as used. It succeeds only when the
// step is newer than the last one accepted for this user, in one atomic
// statement, so a code (or a concurrent duplicate) cannot be accepted twice.
func (s *Service) ClaimTOTPStep(userID int64, step int64) bool {
	res, err := s.DB().Exec("UPDATE users SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?", step, userID, step)
	if err != nil {
		logger.Error("ClaimTOTPStep: update failed uid=%d step=%d err=%v", userID, step, err)
		return false
	}
	n, err := res.RowsAffected()
	if err != nil {
		logger.Error("ClaimTOTPStep: rows_affected failed uid=%d step=%d err=%v", userID, step, err)
		return false
	}
	return n > 0
}

func (s *Service) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("session_token")
	if err != nil {
		logger.Info("AUTH logout no_session_token")
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	tokenString := cookie.Value
	token, _, parseErr := new(jwt.Parser).ParseUnverified(tokenString, jwt.MapClaims{})
	if parseErr != nil {
		logger.Warn("AUTH logout session token unparseable, skipping blocklist: %v", parseErr)
	}
	var claims jwt.MapClaims
	var claimsOK bool
	if token != nil {
		claims, claimsOK = token.Claims.(jwt.MapClaims)
	}
	if claimsOK {
		if jti, ok := claims["jti"].(string); ok {
			if exp, ok := claims["exp"].(float64); ok && redis.Client() != nil {
				remaining := time.Until(time.Unix(int64(exp), 0))
				if remaining < 0 {
					remaining = 0
				}
				if err := redis.Client().Set(context.Background(), "blocklist:"+jti, "1", remaining).Err(); err != nil {
					logger.Error("AUTH logout blocklist_set_fail jti=%s err=%v", jti, err)
				} else {
					logger.Info("AUTH logout blocklisted jti=%s remaining=%s", jti, remaining.String())
				}
			}
		}
	}

	refreshCookie, err := r.Cookie("refresh_token")
	if err == nil {
		hashedToken := HashToken(refreshCookie.Value)
		var uid int64
		var sid sql.NullString
		qerr := s.DB().QueryRow("SELECT user_id, sid FROM refresh_tokens WHERE token_hash = ?", hashedToken).Scan(&uid, &sid)
		switch {
		case qerr == nil && sid.String != "":
			if rerr := s.Sessions.Revoke(r.Context(), uid, sid.String); rerr != nil {
				logger.Error("AUTH logout session revoke failed uid=%d sid=%s err=%v", uid, sid.String, rerr)
			}
		case qerr != nil && !errors.Is(qerr, sql.ErrNoRows):
			logger.Error("AUTH logout session lookup failed token_hash_prefix=%s err=%v", hashedToken[:12], qerr)
		}
		if _, err := s.DB().Exec("DELETE FROM refresh_tokens WHERE token_hash = ?", hashedToken); err != nil {
			logger.Error("AUTH logout delete_refresh_fail token_hash_prefix=%s err=%v", hashedToken[:12], err)
		} else {
			logger.Info("AUTH logout deleted_refresh token_hash_prefix=%s", hashedToken[:12])
		}
	} else {
		logger.Info("AUTH logout no_refresh_cookie")
	}

	cookies := []string{"session_token", "refresh_token", "mfa_pending"}
	for _, name := range cookies {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   true,
			SameSite: http.SameSiteLaxMode,
		})
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}
func (s *Service) ValidateRequest(r *http.Request, secret string) error {
	signature := r.Header.Get("X-Signature")
	if signature == "" {
		return fmt.Errorf("missing signature")
	}

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		return fmt.Errorf("cannot read body")
	}
	r.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

	expected := SignPayload(secret, string(bodyBytes))
	if !hmac.Equal([]byte(signature), []byte(expected)) {
		return fmt.Errorf("invalid signature")
	}
	return nil
}
