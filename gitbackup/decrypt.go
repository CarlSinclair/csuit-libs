package gitbackup

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp"
)

// ErrNeedsKey means the backup holds encrypted files and no private key was
// supplied to read them.
var ErrNeedsKey = errors.New("this backup is encrypted: supply your PGP private key to read it")

// Decryptor reads encrypted backup files with an operator-supplied private key
// (armored, optionally passphrase protected). The key lives in memory for one
// call and is never written anywhere.
type Decryptor struct {
	ArmoredKey string
	Passphrase string
}

func (d *Decryptor) keyring() (openpgp.EntityList, error) {
	ring, err := openpgp.ReadArmoredKeyRing(strings.NewReader(d.ArmoredKey))
	if err != nil {
		return nil, fmt.Errorf("the PGP key could not be read: %w", err)
	}
	pass := []byte(d.Passphrase)
	usable := 0
	for _, e := range ring {
		if e.PrivateKey == nil {
			continue
		}
		if e.PrivateKey.Encrypted {
			if err := e.PrivateKey.Decrypt(pass); err != nil {
				return nil, errors.New("wrong passphrase for the PGP key")
			}
		}
		for _, s := range e.Subkeys {
			if s.PrivateKey != nil && s.PrivateKey.Encrypted {
				if err := s.PrivateKey.Decrypt(pass); err != nil {
					return nil, errors.New("wrong passphrase for the PGP key")
				}
			}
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
		if d == nil || strings.TrimSpace(d.ArmoredKey) == "" {
			return nil, ErrNeedsKey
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
