package selfbackup

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"

	"github.com/CarlSinclair/csuit-libs/gitbackup"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/validate"
)

const (
	KeyMode       = "backup_mode"
	KeyRepoURL    = "backup_git_repo_url"
	KeyBranch     = "backup_git_branch"
	KeyToken      = "backup_git_token"
	KeyPassphrase = "backup_encryption_password"

	ModeHosted     = "hosted"
	ModeSelfHosted = "self_hosted"

	Destination = "self_hosted_git"
)

var (
	ErrRepoRequired       = errors.New("backup_git_repo_url_required")
	ErrTokenRequired      = errors.New("backup_git_token_required")
	ErrPassphraseRequired = errors.New("backup_encryption_password_required")
	ErrPassphraseWeak     = errors.New("userkit_err_weak_password")
)

type Settings struct {
	Mode       string
	RepoURL    string
	Branch     string
	Token      string
	Passphrase string
}

func Load(get func(key string) string) Settings {
	s := Settings{
		Mode:       strings.TrimSpace(get(KeyMode)),
		RepoURL:    strings.TrimSpace(get(KeyRepoURL)),
		Branch:     strings.TrimSpace(get(KeyBranch)),
		Token:      strings.TrimSpace(get(KeyToken)),
		Passphrase: strings.TrimSpace(get(KeyPassphrase)),
	}
	if s.Mode == "" {
		s.Mode = ModeHosted
	}
	return s
}

func (s Settings) SelfHosted() bool { return s.Mode == ModeSelfHosted }

func (s Settings) Complete() bool {
	return s.RepoURL != "" && s.Token != "" && s.Passphrase != ""
}

func (s Settings) Validate() error {
	if !s.SelfHosted() {
		return nil
	}
	switch {
	case s.RepoURL == "":
		return ErrRepoRequired
	case s.Token == "":
		return ErrTokenRequired
	case s.Passphrase == "":
		return ErrPassphraseRequired
	case len(validate.PasswordStrengthErrors(s.Passphrase)) > 0:
		return ErrPassphraseWeak
	}
	return nil
}

func (s Settings) EffectiveBranch() string {
	if s.Branch == "" {
		return gitbackup.DefaultBranch
	}
	return s.Branch
}

type Runs interface {
	Start(destination string) (int64, error)
	Finish(id int64, status, errMsg string) error
}

type Engine struct {
	Settings func() Settings
	Runs     Runs
	Prefix   func() string
	Dump     func() ([]byte, error)
	DumpName string
	Open     *gitbackup.OpenOptions
	Extra    func() (map[string][]byte, error)
	OnFail   func(err error)
}

func (e *Engine) finish(id int64, status, msg string) {
	if err := e.Runs.Finish(id, status, msg); err != nil {
		logger.Error("Backup: failed to record run result run_id=%d status=%q err=%v", id, status, err)
	}
}

func (e *Engine) fail(id int64, what string, err error) (bool, string) {
	logger.Error("Backup: %s run_id=%d err=%v", what, id, err)
	e.finish(id, "failed", err.Error())
	alert := fmt.Errorf("%s: %w", what, err)
	if e.OnFail != nil {
		e.OnFail(alert)
	} else {
		logger.SendTelegramMessageSync("Self-hosted backup failed: " + alert.Error())
	}
	return false, what + ": " + err.Error()
}

func (e *Engine) Run() (bool, string) {
	s := e.Settings()
	if !s.SelfHosted() {
		logger.Info("Backup: hosted mode, taken by the controller, tenant run is a no-op")
		return true, "hosted backups are handled by the controller"
	}
	if s.RepoURL == "" || s.Token == "" {
		logger.Info("Backup: self-hosted Git destination not configured yet, skipping")
		return true, "self-hosted Git destination not configured yet"
	}
	if s.Passphrase == "" {
		logger.Error("Backup: self-hosted backup refused, no backup encryption password is set")
		return false, "backup encryption password not set"
	}
	id, err := e.Runs.Start(Destination)
	if err != nil {
		logger.Error("Backup: failed to record run start err=%v", err)
		return false, "failed to record run: " + err.Error()
	}
	dump, err := e.Dump()
	if err != nil {
		return e.fail(id, "database dump failed", err)
	}
	var warnings []string
	if e.Open != nil && bytes.HasPrefix(dump, []byte("SQLite format 3\x00")) {
		return e.fail(id, "decrypting the dump failed", fmt.Errorf("Open is set but the dump is a SQLite file, which would be corrupted; SQLite apps carry their sealing key inside the file"))
	}
	if e.Open != nil {
		dump, warnings, err = gitbackup.OpenDumpSecrets(dump, *e.Open)
		if err != nil {
			return e.fail(id, "decrypting the dump failed", err)
		}
		if len(warnings) > 0 {
			logger.Warn("Backup: run_id=%d %d sealed values left sealed in the dump: %v", id, len(warnings), warnings)
		}
	}
	name := e.DumpName
	if name == "" {
		name = "dump.sql"
	}
	files := map[string][]byte{name: dump}
	var notes []string
	if len(warnings) > 0 {
		notes = append(notes, fmt.Sprintf("%d sealed values could not be decrypted and were left sealed", len(warnings)))
	}
	if e.Extra != nil {
		extra, xerr := e.Extra()
		if xerr != nil {
			logger.Error("Backup: extra files could not be read run_id=%d err=%v", id, xerr)
			notes = append(notes, "extra files are missing from this backup: "+xerr.Error())
		}
		for k, v := range extra {
			files[k] = v
		}
	}
	enc := &gitbackup.Encryptor{Passphrase: s.Passphrase, Want: func(string, int64) bool { return true }}
	if err := gitbackup.BackupFilesToGitOpts(s.RepoURL, s.Token, s.EffectiveBranch(), e.Prefix(), files, nil, gitbackup.Options{Encrypt: enc}); err != nil {
		return e.fail(id, "push failed", err)
	}
	note := strings.Join(notes, "; ")
	e.finish(id, "succeeded", note)
	logger.Info("Backup: self-hosted Git run succeeded run_id=%d", id)
	return true, note
}

type MySQLConn struct {
	Host, Port, User, Pass, Name string
}

func MySQLConnFrom(get func(string) string) MySQLConn {
	c := MySQLConn{
		Host: strings.TrimSpace(get("DB_HOST")),
		Port: strings.TrimSpace(get("DB_PORT")),
		User: strings.TrimSpace(get("DB_USER")),
		Pass: get("DB_PASS"),
		Name: strings.TrimSpace(get("DB_NAME")),
	}
	if c.Port == "" {
		c.Port = "3306"
	}
	return c
}

func (c MySQLConn) Dump() ([]byte, error) {
	if c.User == "" || c.Name == "" {
		return nil, fmt.Errorf("DB_USER/DB_NAME not set")
	}
	cmd := exec.Command("mysqldump", "-h", c.Host, "-P", c.Port, "-u", c.User,
		"--single-transaction", "--quick", "--routines", "--triggers", c.Name)
	cmd.Env = append(cmd.Environ(), "MYSQL_PWD="+c.Pass)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("mysqldump: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if stdout.Len() == 0 {
		return nil, fmt.Errorf("mysqldump produced no output")
	}
	return stdout.Bytes(), nil
}

func TenantPrefix(adminURL, publicHost string) string {
	host := ""
	for _, raw := range []string{adminURL, publicHost} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			host = u.Hostname()
			break
		}
		if !strings.Contains(raw, "://") {
			host = raw
			break
		}
	}
	if host == "" {
		return "default"
	}
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.' {
			return r
		}
		return '-'
	}, strings.ToLower(host))
}
