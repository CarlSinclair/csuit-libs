// Package cproofsettings is the one reader and writer of CProof's settings
// table, used by the CProof process and by the CSuit dashboard that edits it.
// Secret rows are sealed with the settings key kept in the same database, the
// same keyring the hub products use.
package cproofsettings

import (
	"database/sql"

	"github.com/CarlSinclair/csuit-libs/settingstore"
)

var SealedKeys = map[string]bool{
	"sso_client_secret":                 true,
	"telegram_bot_token":                true,
	"telegram_webhook_secret":           true,
	"smtp_pass":                         true,
	"redis_password":                    true,
	"referral_key":                      true,
	"cproof_stripe_secret_key_test":     true,
	"cproof_stripe_secret_key_live":     true,
	"cproof_stripe_webhook_secret_test": true,
	"cproof_stripe_webhook_secret_live": true,
	"cproof_asaas_api_key":              true,
	"cproof_asaas_api_key_test":         true,
	"cproof_asaas_webhook_token":        true,
}

type Store = settingstore.Store

func Open(db *sql.DB) (*Store, error) {
	return settingstore.Open(db, "cproof", func(key string) bool { return SealedKeys[key] })
}
