package secretbox

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// purposeBase is the label every product seals its stored secrets under. A
// purpose is appended to it, so a value made for one use opens as no other.
const purposeBase = "csuit/secret"

// PurposeLabel is the label of one purpose, such as "store/smtp_pass". An
// empty purpose is the shared label that values had before purposes existed.
func PurposeLabel(purpose string) string {
	if purpose == "" {
		return purposeBase
	}
	return purposeBase + "/" + purpose
}

func IsSealed(v string) bool {
	return strings.HasPrefix(v, PrefixV1) || strings.HasPrefix(v, PrefixV2)
}

// WrongKey reports that a value did not open because of the key or the label,
// not because it is damaged in form.
func WrongKey(err error) bool { return errors.Is(err, ErrAuth) || errors.Is(err, ErrUnknownKey) }

func (k *Keyring) SealFor(purpose, plain string) (string, error) {
	return k.Seal(PurposeLabel(purpose), plain)
}

// OpenFor opens a value under the label of its purpose and then under the
// shared label of older values. When neither fits, the error is the one of the
// purpose.
func (k *Keyring) OpenFor(purpose, stored string) (string, error) {
	plain, err := k.Open(PurposeLabel(purpose), stored)
	if err == nil || purpose == "" || !errors.Is(err, ErrAuth) {
		return plain, err
	}
	if old, oldErr := k.Open(purposeBase, stored); oldErr == nil {
		return old, nil
	}
	return "", err
}

// OpensOnlyShared reports a value that still has the shared label and needs
// sealing again for its purpose.
func (k *Keyring) OpensOnlyShared(purpose, stored string) (bool, error) {
	if purpose == "" || !strings.HasPrefix(stored, PrefixV2) {
		return false, nil
	}
	if _, err := k.Open(PurposeLabel(purpose), stored); err == nil {
		return false, nil
	}
	if _, err := k.Open(purposeBase, stored); err != nil {
		return false, err
	}
	return true, nil
}

// ParseKeyring is FromKey for a base64 key.
func ParseKeyring(keyB64 string) (*Keyring, error) {
	key, err := ParseKey(keyB64)
	if err != nil {
		return nil, err
	}
	return FromKey(key)
}

const keyRefreshInterval = 15 * time.Second

// EnvKey is the encryption key a process gets in its environment. The key can
// be replaced while the process runs.
type EnvKey struct {
	Name string
	// Refresh asks for the present key when the one held does not open a
	// value, which happens to a process that started while the key was being
	// rotated. An empty answer means there is nobody to ask.
	Refresh func() (keyB64 string, err error)

	mu        sync.RWMutex
	ring      *Keyring
	raw       []byte
	refreshMu sync.Mutex
	asked     time.Time
}

// Keyring returns the ring of the held key, read from the environment on first
// use and again for as long as there is no usable one.
func (e *EnvKey) Keyring() (*Keyring, error) {
	e.mu.RLock()
	ring := e.ring
	e.mu.RUnlock()
	if ring != nil {
		return ring, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ring != nil {
		return e.ring, nil
	}
	v := strings.TrimSpace(os.Getenv(e.Name))
	if v == "" {
		return nil, fmt.Errorf("%s: %w", e.Name, ErrNoKey)
	}
	raw, err := ParseKey(v)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", e.Name, err)
	}
	if e.ring, err = FromKey(raw); err != nil {
		return nil, fmt.Errorf("%s: %w", e.Name, err)
	}
	e.raw = raw
	return e.ring, nil
}

// Reload replaces the key here and in the environment. A bad key leaves the
// held one untouched.
func (e *EnvKey) Reload(keyB64 string) error {
	_, err := e.install(keyB64)
	return err
}

func (e *EnvKey) install(keyB64 string) (changed bool, err error) {
	keyB64 = strings.TrimSpace(keyB64)
	raw, err := ParseKey(keyB64)
	if err != nil {
		return false, fmt.Errorf("reload %s: %w", e.Name, err)
	}
	ring, err := FromKey(raw)
	if err != nil {
		return false, fmt.Errorf("reload %s: %w", e.Name, err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ring != nil && bytes.Equal(e.raw, raw) {
		return false, nil
	}
	if err := os.Setenv(e.Name, keyB64); err != nil {
		return false, fmt.Errorf("reload %s: setenv: %w", e.Name, err)
	}
	e.ring, e.raw = ring, raw
	return true, nil
}

func (e *EnvKey) refresh() (bool, error) {
	if e.Refresh == nil {
		return false, nil
	}
	e.refreshMu.Lock()
	defer e.refreshMu.Unlock()
	if time.Since(e.asked) < keyRefreshInterval {
		return false, nil
	}
	e.asked = time.Now()
	fresh, err := e.Refresh()
	if err != nil || fresh == "" {
		return false, err
	}
	return e.install(fresh)
}

func (e *EnvKey) Seal(purpose, plain string) (string, error) {
	ring, err := e.Keyring()
	if err != nil {
		return "", err
	}
	return ring.SealFor(purpose, plain)
}

// Open returns a value that was never sealed as it is.
func (e *EnvKey) Open(purpose, stored string) (string, error) {
	if !IsSealed(stored) {
		return stored, nil
	}
	plain, err := e.open(purpose, stored)
	if err == nil || !(WrongKey(err) || errors.Is(err, ErrNoKey) || errors.Is(err, errBadKey)) {
		return plain, err
	}
	changed, rerr := e.refresh()
	if rerr != nil {
		logger.Warn("secretbox: %s did not open a value and the present key could not be fetched purpose=%q: %v", e.Name, purpose, rerr)
		return "", err
	}
	if !changed {
		return "", err
	}
	logger.Warn("secretbox: this process held a missing or stale %s; it now has the controller's present key", e.Name)
	return e.open(purpose, stored)
}

func (e *EnvKey) open(purpose, stored string) (string, error) {
	ring, err := e.Keyring()
	if err != nil {
		return "", err
	}
	return ring.OpenFor(purpose, stored)
}

// SealWithKey and OpenWithKey work under a key that is passed in, for code
// that holds an old and a new key at the same time. OpenWithKey returns a value
// that was never sealed as it is.
func SealWithKey(purpose, plain, keyB64 string) (string, error) {
	ring, err := ParseKeyring(keyB64)
	if err != nil {
		return "", err
	}
	return ring.SealFor(purpose, plain)
}

func OpenWithKey(purpose, stored, keyB64 string) (string, error) {
	if !IsSealed(stored) {
		return stored, nil
	}
	ring, err := ParseKeyring(keyB64)
	if err != nil {
		return "", err
	}
	return ring.OpenFor(purpose, stored)
}
