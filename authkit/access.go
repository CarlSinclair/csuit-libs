package authkit

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/redis"
	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrAccessInvalid     = errors.New("authkit: access token invalid or expired")
	ErrAccessRevoked     = errors.New("authkit: access token revoked")
	ErrAccessUnavailable = errors.New("authkit: access token could not be verified")
)

type Access struct {
	UserID int64
	SID    string
	JTI    string
	IAT    int64
}

func claimUserID(claims jwt.MapClaims) (int64, bool) {
	switch v := claims["user_id"].(type) {
	case float64:
		if v < 1 || v > math.MaxInt64/2 || v != math.Trunc(v) {
			return 0, false
		}
		return int64(v), true
	}
	return 0, false
}

func (s *Service) VerifyAccess(ctx context.Context, tokenString string) (Access, error) {
	var out Access
	token, err := jwt.Parse(tokenString, func(t *jwt.Token) (interface{}, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return []byte(s.Secret()), nil
	})
	if err != nil || token == nil || !token.Valid {
		return out, fmt.Errorf("%w: %v", ErrAccessInvalid, err)
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return out, fmt.Errorf("%w: claims", ErrAccessInvalid)
	}
	if scope, _ := claims["scope"].(string); scope != "access" {
		return out, fmt.Errorf("%w: scope", ErrAccessInvalid)
	}
	uid, ok := claimUserID(claims)
	if !ok {
		logger.Error("AUTH access token has unusable user_id claim type=%T", claims["user_id"])
		return out, fmt.Errorf("%w: user_id", ErrAccessInvalid)
	}
	out.UserID = uid
	out.SID, _ = claims["sid"].(string)
	out.JTI, _ = claims["jti"].(string)
	if iat, ok := claims["iat"].(float64); ok {
		out.IAT = int64(iat)
	}

	if out.SID != "" {
		alive, err := s.Sessions.Valid(ctx, uid, out.SID)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				logger.Warn("AUTH access session check aborted by client, rejecting uid=%d sid=%s err=%v", uid, out.SID, err)
				return out, fmt.Errorf("%w: %v", ErrAccessUnavailable, err)
			}
			logger.Error("AUTH access session check failed, rejecting uid=%d sid=%s err=%v", uid, out.SID, err)
			return out, fmt.Errorf("%w: %v", ErrAccessUnavailable, err)
		}
		if !alive {
			return out, ErrAccessRevoked
		}
	}
	if out.JTI != "" {
		if !s.RedisConfigured() || redis.Client() == nil {
			logger.Error("AUTH access blocklist unavailable, redis not configured, rejecting uid=%d jti=%s", uid, out.JTI)
			return out, ErrAccessUnavailable
		}
		n, err := redis.Client().Exists(ctx, "blocklist:"+out.JTI).Result()
		if err != nil {
			if errors.Is(err, context.Canceled) {
				logger.Warn("AUTH access blocklist lookup aborted by client, rejecting uid=%d jti=%s err=%v", uid, out.JTI, err)
				return out, fmt.Errorf("%w: %v", ErrAccessUnavailable, err)
			}
			logger.Error("AUTH access blocklist lookup failed, rejecting uid=%d jti=%s err=%v", uid, out.JTI, err)
			return out, fmt.Errorf("%w: %v", ErrAccessUnavailable, err)
		}
		if n > 0 {
			return out, ErrAccessRevoked
		}
	}
	return out, nil
}
