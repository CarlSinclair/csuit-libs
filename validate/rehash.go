package validate

import (
	"database/sql"

	"github.com/CarlSinclair/csuit-libs/logger"
	"golang.org/x/crypto/bcrypt"
)

// UpgradePassword stores a fresh hash when a correct password was checked
// against one of another cost, so accounts move to BcryptCost as their owners
// sign in. Failures are logged only: the sign-in itself is already valid.
func UpgradePassword(db *sql.DB, userID int64, plain, stored string) {
	cost, err := bcrypt.Cost([]byte(stored))
	if err != nil {
		logger.Error("password upgrade: reading the hash cost failed uid=%d: %v", userID, err)
		return
	}
	if cost == BcryptCost {
		return
	}
	next, err := HashPassword(plain)
	if err != nil {
		logger.Error("password upgrade: hashing failed uid=%d: %v", userID, err)
		return
	}
	res, err := db.Exec(`UPDATE users SET password_hash = ? WHERE id = ? AND password_hash = ?`, next, userID, stored)
	if err != nil {
		logger.Error("password upgrade: storing the new hash failed uid=%d from_cost=%d: %v", userID, cost, err)
		return
	}
	n, err := res.RowsAffected()
	if err != nil {
		logger.Error("password upgrade: result unknown uid=%d: %v", userID, err)
		return
	}
	if n == 0 {
		logger.Warn("password upgrade: hash changed meanwhile, skipped uid=%d", userID)
		return
	}
	logger.Info("password upgrade: uid=%d cost %d -> %d", userID, cost, BcryptCost)
}
