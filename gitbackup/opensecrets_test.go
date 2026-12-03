package gitbackup

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenDumpSecretsAndPassphraseRoundTrip(t *testing.T) {
	open := func(p, s string) (string, error) {
		switch {
		case s == "enc:v1:AAA" && p == "store/gw":
			return "it's a\nsecret\\x", nil
		case s == "enc:v1:BBB" && p == "":
			return "shared", nil
		}
		return "", errors.New("no")
	}
	dump := []byte("INSERT INTO t VALUES ('gw','enc:v1:AAA'),('k2','enc:v1:BBB'),('k3','enc:v2:ZZZ'),('x','plain');")
	got, warn, err := OpenDumpSecrets(dump, OpenOptions{Open: open, HintPrefixes: []string{"store/"}})
	if err != nil {
		t.Fatal(err)
	}
	want := `INSERT INTO t VALUES ('gw','it\'s a\nsecret\\x'),('k2','shared'),('k3','enc:v2:ZZZ'),('x','plain');`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if len(warn) != 1 || !strings.Contains(warn[0], "k3") {
		t.Fatalf("warnings %v", warn)
	}
	if _, _, err := OpenDumpSecrets(dump, OpenOptions{}); err == nil {
		t.Fatalf("no decryptor must fail")
	}

	dst := filepath.Join(t.TempDir(), "d.pgp")
	if err := EncryptReaderPassphrase("correct horse", strings.NewReader(string(got)), dst); err != nil {
		t.Fatal(err)
	}
	enc, _ := os.ReadFile(dst)
	files := map[string][]byte{"dump.sql.pgp": enc}
	if out, err := DecryptFiles(files, &Decryptor{Passphrase: "correct horse"}); err != nil || string(out["dump.sql"]) != string(got) {
		t.Fatalf("round trip failed: %v", err)
	}
	if _, err := DecryptFiles(files, &Decryptor{Passphrase: "wrong"}); err == nil {
		t.Fatalf("wrong passphrase must fail")
	}
	if err := EncryptReaderPassphrase("", strings.NewReader("x"), dst); err == nil {
		t.Fatalf("empty passphrase must fail")
	}
	cmd := exec.Command("gpg", "--batch", "--pinentry-mode", "loopback", "--passphrase", "correct horse", "--homedir", t.TempDir(), "-d", dst)
	if out, err := cmd.Output(); err != nil || string(out) != string(got) {
		t.Fatalf("gpg could not read the backup: %v %q", err, out)
	}
}
