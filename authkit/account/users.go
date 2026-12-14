package account

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/authkit"
	"github.com/CarlSinclair/csuit-libs/validate"
)

const (
	recoveryCodeNum = 10
	purposeLink     = "tglink"
	purposeReset    = "reset"
)

var errWeakPassword = errors.New("password does not meet the strength rules")

type row struct {
	ID         int64
	Email      string
	Lang       string
	Hash       string
	TOTPSecret string
	TOTPOn     bool
	TG         int64
	Active     bool
}

func (a row) TOTPSetup() bool { return !a.TOTPOn && a.TOTPSecret != "" }

const rowCols = `id, email, lang, password_hash, totp_secret, is_2fa_enabled, telegram_chat_id, active`

func scanRow(sc interface{ Scan(...any) error }) (row, error) {
	var a row
	var on, active int
	if err := sc.Scan(&a.ID, &a.Email, &a.Lang, &a.Hash, &a.TOTPSecret, &on, &a.TG, &active); err != nil {
		return a, err
	}
	a.TOTPOn, a.Active = on == 1, active == 1
	return a, nil
}

func (k *Kit) openRow(a row) (row, error) {
	if k.cfg.OpenTOTP == nil || a.TOTPSecret == "" {
		return a, nil
	}
	plain, err := k.cfg.OpenTOTP(a.ID, a.TOTPSecret)
	if err != nil {
		return a, fmt.Errorf("%s open totp secret for %d: %w", k.cfg.Name, a.ID, err)
	}
	a.TOTPSecret = plain
	return a, nil
}

func (k *Kit) row(id int64) (row, error) {
	a, err := scanRow(k.db.QueryRow(`SELECT `+rowCols+` FROM users WHERE id=?`, id))
	if err != nil {
		return a, fmt.Errorf("%s account %d: %w", k.cfg.Name, id, err)
	}
	return k.openRow(a)
}

func (k *Kit) rowByEmail(email string) (row, bool, error) {
	a, err := scanRow(k.db.QueryRow(`SELECT `+rowCols+` FROM users WHERE email=?`, email))
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	if err != nil {
		return a, false, fmt.Errorf("%s account by email: %w", k.cfg.Name, err)
	}
	a, err = k.openRow(a)
	return a, err == nil, err
}

func (k *Kit) rowByHandle(handle string) (row, bool, error) {
	a, err := scanRow(k.db.QueryRow(`SELECT `+rowCols+` FROM users WHERE handle=? AND handle<>''`, strings.TrimPrefix(strings.TrimSpace(handle), "@")))
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	if err != nil {
		return a, false, fmt.Errorf("%s account by handle: %w", k.cfg.Name, err)
	}
	a, err = k.openRow(a)
	return a, err == nil, err
}

func hashPassword(pw string) (string, error) {
	if len(pw) > 72 || len(validate.PasswordStrengthErrors(pw)) > 0 {
		return "", errWeakPassword
	}
	h, err := validate.HashPassword(pw)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return h, nil
}

func checkPassword(hash, pw string) bool {
	if hash == "" {
		return false
	}
	return validate.CheckPasswordHash(pw, hash)
}

// AdminSetPassword sets an account's password from an operator form. It runs
// the shared strength rules (validate.PasswordStrengthErrors) and returns
// errWeakPassword for a password that fails them.
func (k *Kit) AdminSetPassword(id int64, pw string) error {
	hash, err := hashPassword(pw)
	if err != nil {
		return err
	}
	return k.setPassword(id, hash)
}

// IsWeakPassword reports whether err is the shared password-strength refusal.
func IsWeakPassword(err error) bool { return errors.Is(err, errWeakPassword) }

func (k *Kit) setPassword(id int64, hash string) error {
	if _, err := k.db.Exec(`UPDATE users SET password_hash=? WHERE id=?`, hash, id); err != nil {
		return fmt.Errorf("%s set password for %d: %w", k.cfg.Name, id, err)
	}
	return nil
}

func (k *Kit) setTOTP(id int64, secret string, on bool) error {
	v := 0
	if on {
		v = 1
	}
	if k.cfg.SealTOTP != nil && secret != "" {
		sealed, err := k.cfg.SealTOTP(id, secret)
		if err != nil {
			return fmt.Errorf("%s seal totp for %d: %w", k.cfg.Name, id, err)
		}
		secret = sealed
	}
	if _, err := k.db.Exec(`UPDATE users SET totp_secret=?, is_2fa_enabled=?, totp_last_step=0 WHERE id=?`, secret, v, id); err != nil {
		return fmt.Errorf("%s set totp for %d: %w", k.cfg.Name, id, err)
	}
	return nil
}

func (k *Kit) setTelegramChat(id, chat int64) error {
	if chat != 0 {
		if _, err := k.db.Exec(`UPDATE users SET telegram_chat_id=0 WHERE telegram_chat_id=? AND id<>?`, chat, id); err != nil {
			return fmt.Errorf("%s unlink telegram chat %d from others: %w", k.cfg.Name, chat, err)
		}
	}
	if _, err := k.db.Exec(`UPDATE users SET telegram_chat_id=? WHERE id=?`, chat, id); err != nil {
		return fmt.Errorf("%s link telegram chat %d to %d: %w", k.cfg.Name, chat, id, err)
	}
	return nil
}

func (k *Kit) replaceRecoveryCodes(id int64) ([]string, error) {
	tx, err := k.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("%s begin recovery rotation for %d: %w", k.cfg.Name, id, err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM recovery_codes WHERE user_id=?`, id); err != nil {
		return nil, fmt.Errorf("%s clear recovery codes for %d: %w", k.cfg.Name, id, err)
	}
	codes := make([]string, 0, recoveryCodeNum)
	for i := 0; i < recoveryCodeNum; i++ {
		code, hash, err := authkit.NewRecoveryCode()
		if err != nil {
			return nil, fmt.Errorf("%s generate recovery code: %w", k.cfg.Name, err)
		}
		if _, err := tx.Exec(`INSERT INTO recovery_codes(user_id,code) VALUES(?,?)`, id, hash); err != nil {
			return nil, fmt.Errorf("%s store recovery code for %d: %w", k.cfg.Name, id, err)
		}
		codes = append(codes, code)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("%s commit recovery codes for %d: %w", k.cfg.Name, id, err)
	}
	return codes, nil
}

func (k *Kit) unusedRecoveryCodes(id int64) (int, error) {
	var n int
	if err := k.db.QueryRow(`SELECT COUNT(*) FROM recovery_codes WHERE user_id=? AND used=0`, id).Scan(&n); err != nil {
		return 0, fmt.Errorf("%s count recovery codes for %d: %w", k.cfg.Name, id, err)
	}
	return n, nil
}

func (k *Kit) clearRecoveryCodes(id int64) error {
	if _, err := k.db.Exec(`DELETE FROM recovery_codes WHERE user_id=?`, id); err != nil {
		return fmt.Errorf("%s clear recovery codes for %d: %w", k.cfg.Name, id, err)
	}
	return nil
}

func (k *Kit) storeToken(token string, id int64, purpose string, ttl time.Duration) error {
	if _, err := k.db.Exec(`INSERT INTO login_tokens(token_hash,user_id,purpose,expires_at) VALUES(?,?,?,?)`,
		authkit.HashToken(token), id, purpose, time.Now().Add(ttl).Unix()); err != nil {
		return fmt.Errorf("%s store %s token for %d: %w", k.cfg.Name, purpose, id, err)
	}
	return nil
}

func (k *Kit) consumeToken(token, purpose string) (int64, bool, error) {
	return ConsumeToken(k.db, k.cfg.MySQL, k.cfg.Name, token, purpose)
}

// ConsumeToken spends a one-time login_tokens entry of the given purpose and
// returns its user. ok is false for an unknown, used or expired token. Hosts
// that keep their own sign-in flow on the shared schema use it directly.
func ConsumeToken(db *sql.DB, mysql bool, name, token, purpose string) (int64, bool, error) {
	var uid int64
	now := time.Now().Unix()
	hash := authkit.HashToken(token)
	if mysql {
		res, err := db.Exec(`UPDATE login_tokens SET used_at=? WHERE token_hash=? AND purpose=? AND used_at IS NULL AND expires_at>?`, now, hash, purpose, now)
		if err != nil {
			return 0, false, fmt.Errorf("%s consume %s token: %w", name, purpose, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, false, fmt.Errorf("%s consume %s token: %w", name, purpose, err)
		}
		if n == 0 {
			return 0, false, nil
		}
		if err := db.QueryRow(`SELECT user_id FROM login_tokens WHERE token_hash=?`, hash).Scan(&uid); err != nil {
			return 0, false, fmt.Errorf("%s read consumed %s token: %w", name, purpose, err)
		}
		return uid, true, nil
	}
	err := db.QueryRow(`UPDATE login_tokens SET used_at=? WHERE token_hash=? AND purpose=? AND used_at IS NULL AND expires_at>? RETURNING user_id`,
		now, hash, purpose, now).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("%s consume %s token: %w", name, purpose, err)
	}
	return uid, true, nil
}

// MintToken stores a one-time login_tokens entry of the given purpose for an
// account and returns the raw token.
func MintToken(db *sql.DB, name string, id int64, purpose string, ttl time.Duration) (string, error) {
	token, _, err := authkit.NewMagicToken(ttl)
	if err != nil {
		return "", fmt.Errorf("%s %s token for %d: %w", name, purpose, id, err)
	}
	if _, err := db.Exec(`INSERT INTO login_tokens(token_hash,user_id,purpose,expires_at) VALUES(?,?,?,?)`,
		authkit.HashToken(token), id, purpose, time.Now().Add(ttl).Unix()); err != nil {
		return "", fmt.Errorf("%s store %s token for %d: %w", name, purpose, id, err)
	}
	return token, nil
}

func normalizeEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }
