package account

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/authkit"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/mailer"
)

const SetupLinkTTL = 24 * time.Hour

func StoreSetupToken(db *sql.DB, name string, id int64, secret string, ttl time.Duration) error {
	if _, err := db.Exec(`INSERT INTO login_tokens(token_hash,user_id,purpose,expires_at) VALUES(?,?,?,?)`,
		authkit.HashToken(secret), id, purposeMagic, time.Now().Add(ttl).Unix()); err != nil {
		return fmt.Errorf("%s store setup token for user %d: %w", name, id, err)
	}
	return nil
}

func SeedFirstAdmin(db *sql.DB, name, email, secret string, ttl time.Duration, create func(email string) (int64, error)) error {
	return SeedFirstAdminWith(name, email, secret,
		func() (int, error) {
			var n int
			err := db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
			return n, err
		},
		func(addr string) error {
			id, err := create(addr)
			if err != nil {
				return err
			}
			if err := StoreSetupToken(db, name, id, secret, ttl); err != nil {
				return fmt.Errorf("created but the setup link could not be stored: %w", err)
			}
			return nil
		})
}

func SeedFirstAdminWith(name, email, secret string, count func() (int, error), create func(email string) error) error {
	email = strings.TrimSpace(email)
	secret = strings.TrimSpace(secret)
	if email == "" || secret == "" {
		return nil
	}
	n, err := count()
	if err != nil {
		return fmt.Errorf("%s first admin seed: count: %w", name, err)
	}
	if n > 0 {
		return nil
	}
	addr, err := mailer.ValidateAddress(email)
	if err != nil {
		return fmt.Errorf("%s first admin seed: ADMIN_EMAIL %q is invalid: %w", name, email, err)
	}
	addr = normalizeEmail(addr)
	if err := create(addr); err != nil {
		return fmt.Errorf("%s first admin seed for %q: %w", name, addr, err)
	}
	logger.Info("%s: first admin %q created, waiting for the setup link", name, addr)
	return nil
}
