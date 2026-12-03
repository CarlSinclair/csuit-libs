package gitbackup

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// DefaultPublicKeyPath is where the operator's PGP public key lives on a
// provisioned server. The private half is never kept there: the recovery
// scripts import it for a restore and delete it again at the end.
var DefaultPublicKeyPath = "/etc/csuit/backup-pubkey.asc"

// EncryptedSuffix is appended to the repo name of every file stored encrypted.
const EncryptedSuffix = ".pgp"

// HashStore remembers the plaintext hash of each encrypted file as of its last
// successful push. PGP output differs on every run, so without it an unchanged
// file would produce a new blob daily. The store lives outside the backup repo.
type HashStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
}

// Encryptor encrypts selected files to the operator's public key before they
// are staged. Want decides per repo-relative name and plaintext size.
type Encryptor struct {
	Recipients openpgp.EntityList
	// Passphrase, when set, encrypts symmetrically (gpg --decrypt asks for it)
	// instead of to Recipients. Self-hosted tenants supply their own.
	Passphrase string
	Want       func(name string, size int64) bool
	Hashes     HashStore
}

// LoadRecipients reads an armored public key file and checks that at least one
// key in it can encrypt right now.
func LoadRecipients(path string) (openpgp.EntityList, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open backup public key %s: %w", path, err)
	}
	defer f.Close()
	list, err := openpgp.ReadArmoredKeyRing(f)
	if err != nil {
		return nil, fmt.Errorf("parse backup public key %s: %w", path, err)
	}
	now := time.Now()
	usable := openpgp.EntityList{}
	for _, e := range list {
		if _, ok := e.EncryptionKey(now); ok {
			usable = append(usable, e)
		}
	}
	if len(usable) == 0 {
		return nil, fmt.Errorf("backup public key %s has no usable encryption key (expired or revoked?)", path)
	}
	return usable, nil
}

// EncryptReader writes the PGP encryption of src to dstPath.
func EncryptReader(recips openpgp.EntityList, src io.Reader, dstPath string) error {
	return encryptTo(recips, "", src, dstPath)
}

// EncryptReaderPassphrase writes the symmetric PGP encryption of src to dstPath.
func EncryptReaderPassphrase(pass string, src io.Reader, dstPath string) error {
	if pass == "" {
		return fmt.Errorf("empty backup passphrase")
	}
	return encryptTo(nil, pass, src, dstPath)
}

func (e *Encryptor) encrypt(src io.Reader, dstPath string) error {
	if e.Passphrase != "" {
		return EncryptReaderPassphrase(e.Passphrase, src, dstPath)
	}
	return EncryptReader(e.Recipients, src, dstPath)
}

func encryptTo(recips openpgp.EntityList, pass string, src io.Reader, dstPath string) error {
	out, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	cfg := &packet.Config{DefaultCompressionAlgo: packet.CompressionZLIB}
	var w io.WriteCloser
	if pass != "" {
		w, err = openpgp.SymmetricallyEncrypt(out, []byte(pass), nil, cfg)
	} else {
		w, err = openpgp.Encrypt(out, recips, nil, nil, cfg)
	}
	if err != nil {
		out.Close()
		return fmt.Errorf("start encryption: %w", err)
	}
	if _, err := io.Copy(w, src); err != nil {
		w.Close()
		out.Close()
		return fmt.Errorf("encrypt: %w", err)
	}
	if err := w.Close(); err != nil {
		out.Close()
		return fmt.Errorf("finish encryption: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("write %s: %w", dstPath, err)
	}
	return nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashBytes(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
