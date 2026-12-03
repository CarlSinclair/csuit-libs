package gitbackup

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
)

type memHashes map[string]string

func (m memHashes) Get(k string) (string, error) { return m[k], nil }
func (m memHashes) Set(k, v string) error        { m[k] = v; return nil }

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newRemote(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", "-b", "master", dir).CombinedOutput(); err != nil {
		t.Fatalf("init: %v: %s", err, out)
	}
	gitIn(t, dir, "config", "uploadpack.allowFilter", "true")
	gitIn(t, dir, "config", "uploadpack.allowAnySHA1InWant", "true")
	return dir
}

func newKey(t *testing.T) (*openpgp.Entity, string) {
	t.Helper()
	e, err := openpgp.NewEntity("t", "", "t@example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Serialize(w); err != nil {
		t.Fatal(err)
	}
	w.Close()
	p := filepath.Join(t.TempDir(), "pub.asc")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return e, p
}

func TestEncryptedBackupSkipsUnchangedAndDecrypts(t *testing.T) {
	remote := newRemote(t)
	priv, pubPath := newKey(t)
	recips, err := LoadRecipients(pubPath)
	if err != nil {
		t.Fatal(err)
	}
	hashes := memHashes{}
	enc := &Encryptor{Recipients: recips, Hashes: hashes, Want: func(name string, size int64) bool { return !strings.HasPrefix(name, "plain/") }}
	opts := Options{Exact: true, Encrypt: enc}
	push := func(secret string) {
		t.Helper()
		files := map[string][]byte{"key": []byte(secret), "plain/big.bin": []byte("not secret")}
		if err := BackupFilesToGitOpts(remote, "tok", "master", "platform", files, nil, opts); err != nil {
			t.Fatal(err)
		}
	}
	count := func() string { return gitIn(t, remote, "rev-list", "--count", "master") }

	push("one")
	push("one")
	if c := count(); c != "1" {
		t.Fatalf("unchanged content must not create a commit, got %s commits", c)
	}
	push("two")
	if c := count(); c != "2" {
		t.Fatalf("changed content must create one commit, got %s commits", c)
	}
	names := gitIn(t, remote, "ls-tree", "-r", "--name-only", "master")
	if strings.Contains(names, "platform/key\n") || strings.HasSuffix(names, "platform/key") || !strings.Contains(names, "platform/key.pgp") || !strings.Contains(names, "platform/plain/big.bin") {
		t.Fatalf("unexpected tree:\n%s", names)
	}
	blob := exec.Command("git", "-C", remote, "show", "master:platform/key.pgp")
	raw, err := blob.Output()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("two")) {
		t.Fatalf("ciphertext leaks the plaintext")
	}
	md, err := openpgp.ReadMessage(bytes.NewReader(raw), openpgp.EntityList{priv}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(md.UnverifiedBody)
	if err != nil || string(got) != "two" {
		t.Fatalf("decrypted %q err=%v", got, err)
	}
}

func TestExactRemovalHonoursProtect(t *testing.T) {
	remote := newRemote(t)
	files := map[string][]byte{"a": []byte("a"), "b/x": []byte("b"), "c": []byte("c")}
	if err := BackupFilesToGit(remote, "tok", "master", "platform", files, nil); err != nil {
		t.Fatal(err)
	}
	only := map[string][]byte{"a": []byte("a")}
	if err := BackupFilesToGitOpts(remote, "tok", "master", "platform", only, nil, Options{Exact: true, Protect: []string{"b"}}); err != nil {
		t.Fatal(err)
	}
	names := gitIn(t, remote, "ls-tree", "-r", "--name-only", "master")
	if names != "platform/a\nplatform/b/x" {
		t.Fatalf("protected entry must stay and the retired one go, got:\n%s", names)
	}
	if err := BackupFilesToGitOpts(remote, "tok", "master", "platform", only, nil, Options{Exact: true, Protect: []string{""}}); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, remote, "ls-tree", "-r", "--name-only", "master"); got != "platform/a\nplatform/b/x" {
		t.Fatalf("an empty protect prefix must protect everything, got:\n%s", got)
	}
}

func TestTrimKeepPolicy(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	var cs []histCommit
	for d := 400; d >= 0; d-- {
		for _, h := range []int{3, 15} {
			cs = append(cs, histCommit{when: now.AddDate(0, 0, -d).Add(time.Duration(h-12) * time.Hour)})
		}
	}
	keep := TrimKeep(cs, now)
	last := cs[len(cs)-1].when
	var daily, weekly, monthly int
	for _, i := range keep {
		switch age := now.Sub(cs[i].when); {
		case age <= 30*24*time.Hour:
			daily++
		case age <= (30+183)*24*time.Hour:
			weekly++
		default:
			monthly++
		}
	}
	if keep[len(keep)-1] != len(cs)-1 || !cs[keep[len(keep)-1]].when.Equal(last) {
		t.Fatalf("the tip must always be kept")
	}
	if daily < 30 || daily > 32 || weekly < 25 || weekly > 28 || monthly < 6 || monthly > 8 {
		t.Fatalf("daily=%d weekly=%d monthly=%d", daily, weekly, monthly)
	}
	if again := TrimKeep(func() []histCommit {
		var out []histCommit
		for _, i := range keep {
			out = append(out, cs[i])
		}
		return out
	}(), now); len(again) != len(keep) {
		t.Fatalf("trimming is not idempotent: %d then %d", len(keep), len(again))
	}
}

func TestTrimHistoryRewritesAndKeepsTrees(t *testing.T) {
	remote := newRemote(t)
	work := t.TempDir()
	gitIn(t, work, "init", "-q", "-b", "master")
	gitIn(t, work, "remote", "add", "origin", remote)
	now := time.Now().UTC()
	for i := 0; i < 6; i++ {
		_ = os.WriteFile(filepath.Join(work, "f"), []byte{byte('a' + i)}, 0o600)
		gitIn(t, work, "add", "f")
		when := now.AddDate(0, 0, -400).Add(time.Duration(i) * time.Hour).Format(time.RFC3339)
		cmd := exec.Command("git", "-C", work, "-c", "user.name=t", "-c", "user.email=t@e", "commit", "-q", "-m", "c"+string(rune('0'+i)))
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+when, "GIT_COMMITTER_DATE="+when, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("commit: %v: %s", err, out)
		}
	}
	gitIn(t, work, "push", "-q", "origin", "master")
	dropped, err := TrimHistory(remote, "tok", "master", now)
	if err != nil {
		t.Fatal(err)
	}
	if dropped != 5 || gitIn(t, remote, "rev-list", "--count", "master") != "1" {
		t.Fatalf("dropped=%d commits=%s", dropped, gitIn(t, remote, "rev-list", "--count", "master"))
	}
	if got := gitIn(t, remote, "show", "master:f"); got != "f" {
		t.Fatalf("tip tree changed: %q", got)
	}
	if d, err := TrimHistory(remote, "tok", "master", now); err != nil || d != 0 {
		t.Fatalf("second trim dropped=%d err=%v", d, err)
	}
}

func TestDecryptFilesWithPassphraseKey(t *testing.T) {
	priv, pubPath := newKey(t)
	recips, err := LoadRecipients(pubPath)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "c.pgp")
	if err := EncryptReader(recips, strings.NewReader("tenant data"), src); err != nil {
		t.Fatal(err)
	}
	enc, _ := os.ReadFile(src)
	if err := priv.PrivateKey.Encrypt([]byte("pw")); err != nil {
		t.Fatal(err)
	}
	for _, s := range priv.Subkeys {
		if err := s.PrivateKey.Encrypt([]byte("pw")); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	w, _ := armor.Encode(&buf, openpgp.PrivateKeyType, nil)
	if err := priv.SerializePrivateWithoutSigning(w, nil); err != nil {
		t.Fatal(err)
	}
	w.Close()
	files := map[string][]byte{"dump.sql.pgp": enc, "other": []byte("plain")}
	if _, err := DecryptFiles(files, nil); err != ErrNeedsKey {
		t.Fatalf("no key must be ErrNeedsKey, got %v", err)
	}
	if _, err := DecryptFiles(files, &Decryptor{ArmoredKey: buf.String(), Passphrase: "bad"}); err == nil || !strings.Contains(err.Error(), "passphrase") {
		t.Fatalf("wrong passphrase must say so, got %v", err)
	}
	got, err := DecryptFiles(files, &Decryptor{ArmoredKey: buf.String(), Passphrase: "pw"})
	if err != nil || string(got["dump.sql"]) != "tenant data" || string(got["other"]) != "plain" || len(got) != 2 {
		t.Fatalf("got %v err=%v", got, err)
	}
	if _, err := DecryptFiles(files, &Decryptor{ArmoredKey: "-----BEGIN PGP PUBLIC KEY BLOCK-----"}); err == nil {
		t.Fatalf("garbage key must fail")
	}
}
