package gitbackup

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp"
)

// ErrNeedsKey means the backup holds encrypted files and no private key was
// supplied to read them.
var ErrNeedsKey = errors.New("this backup is encrypted: supply your PGP private key to read it")

// Decryptor reads encrypted backup files with an operator-supplied private key
// (armored, no passphrase). A pasted key lives in memory for one call; a key
// loaded from RestoreKeyPath is only as durable as the operator leaves that file.
type Decryptor struct {
	ArmoredKey string
	// Passphrase opens files encrypted symmetrically (self-hosted backups).
	Passphrase string
}

// RestoreKeyPath is where an operator places the private key for the duration
// of a disaster recovery so controllers can restore encrypted tenants at boot
// without anyone pasting it per tenant. The recover script removes it.
var RestoreKeyPath = "/etc/csuit/restore-key.asc"

// LoadRestoreKey returns a Decryptor from RestoreKeyPath, or nil when no key
// file is present (the normal state outside a recovery).
func LoadRestoreKey() (*Decryptor, error) {
	b, err := os.ReadFile(RestoreKeyPath)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading restore key %s: %w", RestoreKeyPath, err)
	}
	return &Decryptor{ArmoredKey: string(b)}, nil
}

func (d *Decryptor) keyring() (openpgp.EntityList, error) {
	ring, err := openpgp.ReadArmoredKeyRing(strings.NewReader(d.ArmoredKey))
	if err != nil {
		return nil, fmt.Errorf("the PGP key could not be read: %w", err)
	}
	usable := 0
	for _, e := range ring {
		if e.PrivateKey == nil {
			continue
		}
		if e.PrivateKey.Encrypted {
			return nil, errors.New("the PGP key is passphrase protected, which is not supported: supply an unprotected key")
		}
		usable++
	}
	if usable == 0 {
		return nil, errors.New("the pasted text holds no PGP private key (this looks like a public key)")
	}
	return ring, nil
}

// DecryptFiles returns files with every <name>.pgp decrypted and renamed to
// <name>. Plain files pass through. With no Decryptor an encrypted file is
// ErrNeedsKey.
func DecryptFiles(files map[string][]byte, d *Decryptor) (map[string][]byte, error) {
	out := make(map[string][]byte, len(files))
	var ring openpgp.EntityList
	for name, data := range files {
		plain, ok := strings.CutSuffix(name, EncryptedSuffix)
		if !ok {
			out[name] = data
			continue
		}
		if d == nil || (strings.TrimSpace(d.ArmoredKey) == "" && d.Passphrase == "") {
			return nil, ErrNeedsKey
		}
		if d.Passphrase != "" {
			b, err := decryptPassphrase(data, d.Passphrase)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", plain, err)
			}
			out[plain] = b
			continue
		}
		if ring == nil {
			var err error
			if ring, err = d.keyring(); err != nil {
				return nil, err
			}
		}
		md, err := openpgp.ReadMessage(bytes.NewReader(data), ring, nil, nil)
		if err != nil {
			return nil, fmt.Errorf("%s: this PGP key cannot decrypt the backup: %w", plain, err)
		}
		b, err := io.ReadAll(md.UnverifiedBody)
		if err != nil {
			return nil, fmt.Errorf("%s: decrypt: %w", plain, err)
		}
		out[plain] = b
	}
	return out, nil
}

func decryptPassphrase(data []byte, pass string) ([]byte, error) {
	tried := false
	md, err := openpgp.ReadMessage(bytes.NewReader(data), nil, func(_ []openpgp.Key, _ bool) ([]byte, error) {
		if tried {
			return nil, errors.New("wrong passphrase")
		}
		tried = true
		return []byte(pass), nil
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("the passphrase cannot decrypt this file: %w", err)
	}
	b, err := io.ReadAll(md.UnverifiedBody)
	if err != nil {
		return nil, fmt.Errorf("decrypt: %w", err)
	}
	return b, nil
}
