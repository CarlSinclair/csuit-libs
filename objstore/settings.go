package objstore

import (
	"strings"
	"sync"
)

const (
	SettingEndpoint        = "r2_endpoint"
	SettingAccountID       = "r2_account_id"
	SettingBucket          = "r2_bucket"
	SettingRegion          = "r2_region"
	SettingAccessKeyID     = "r2_access_key_id"
	SettingSecretAccessKey = "r2_secret_access_key"
	SettingPrefix          = "r2_prefix"
	SettingPublicBase      = "r2_public_base"
)

// SettingKeys lists every platform R2 setting. They are set on the platform only, never per tenant.
var SettingKeys = []string{
	SettingAccountID, SettingEndpoint, SettingBucket, SettingRegion,
	SettingAccessKeyID, SettingSecretAccessKey, SettingPrefix, SettingPublicBase,
}

// ConfigFromSettings reads the platform R2 settings through get, which each app
// backs with its own settings store (and decrypts the two secrets there).
func ConfigFromSettings(get func(key string) string) Config {
	return Config{
		Endpoint:        get(SettingEndpoint),
		AccountID:       get(SettingAccountID),
		Bucket:          get(SettingBucket),
		Region:          get(SettingRegion),
		AccessKeyID:     get(SettingAccessKeyID),
		SecretAccessKey: get(SettingSecretAccessKey),
		Prefix:          get(SettingPrefix),
		PublicBase:      get(SettingPublicBase),
	}.Normalize()
}

// Holder builds the Store from the current settings and rebuilds it when they change.
type Holder struct {
	load   func() Config
	mu     sync.Mutex
	store  *Store
	loaded Config
}

func NewHolder(load func() Config) *Holder { return &Holder{load: load} }

func (h *Holder) Config() Config { return h.load() }

func (h *Holder) Configured() bool { return h.load().Configured() }

func (h *Holder) Store() (*Store, error) {
	cfg := h.load()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.store != nil && h.loaded == cfg {
		return h.store, nil
	}
	st, err := New(cfg)
	if err != nil {
		return nil, err
	}
	h.store, h.loaded = st, cfg
	return st, nil
}

// UnderPrefix places every key under an app's own prefix, after the platform r2_prefix.
func (c Config) UnderPrefix(p string) Config {
	c.Prefix = strings.Trim(strings.Trim(c.Prefix, "/")+"/"+strings.Trim(p, "/"), "/")
	return c
}
