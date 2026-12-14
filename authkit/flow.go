package authkit

import (
	"bytes"
	"crypto/hmac"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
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

func isSQLiteBusy(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "sqlite_busy") ||
		strings.Contains(s, "database is locked") ||
		strings.Contains(s, "sqlite busy")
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
