// Package gitbackup is the product-agnostic hosted-git backup machinery
// shared by every product's control plane. It shells out to
// the system `git` binary (never an in-process library) and streams large
// content straight off disk, so repo history size and payload size do not
// bound the Go heap - the failure mode that OOM-killed a controller on
// 2026-09-01.
//
// Each product pushes into one shared repo under their own prefix
// (`<product>/`, plus `platform/` for host-wide state) and
// serialise through a host-wide advisory lock so their pushes to the one
// branch never race into a non-fast-forward.
package gitbackup

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// DefaultBranch is used when the configured backup branch is blank. The
// shared backup repo predates GitHub's 2020 default-branch rename and still
// uses "master".
const DefaultBranch = "master"

// CommitAuthorName is the identity stamped on backup commits. Overridable so
// a caller can distinguish which control plane pushed a given commit.
var CommitAuthorName = "backup"

// BackupFilesToGit writes the given files into prefix/ of repoURL and pushes
// them, using a fresh blob-filtered clone in a throwaway temp directory. A
// key whose `files` value is nil / whose `streamed` value is "" means "make
// sure this path is gone from the repo". The clone -> stage -> commit -> push
// cycle runs under WithPushLock and is retried up to 3x.
func BackupFilesToGit(repoURL, token, branch, prefix string, files map[string][]byte, streamed map[string]string) error {
	return BackupFilesToGitOpts(repoURL, token, branch, prefix, files, streamed, Options{})
}

// BackupFilesToGitExact is BackupFilesToGit for a caller that sends the
// complete content of its prefix on every run: anything already under prefix/
// that is not in files or streamed is removed, so retired paths and formats
// do not stay in the backup tip forever.
func BackupFilesToGitExact(repoURL, token, branch, prefix string, files map[string][]byte, streamed map[string]string) error {
	return BackupFilesToGitOpts(repoURL, token, branch, prefix, files, streamed, Options{Exact: true})
}

// Options tunes a backup push.
//
// Exact removes retired entries under the prefix. Protect lists repo-relative
// name prefixes that are never removed even in Exact mode (the entries whose
// source could not be read this run, so a transient failure cannot erase the
// last good copy); an empty string protects everything. Encrypt, when set,
// stores the files it selects as <name>.pgp, encrypted to the operator's key,
// and skips the ones whose plaintext hash is unchanged.
type Options struct {
	Exact   bool
	Protect []string
	Encrypt *Encryptor
}

func BackupFilesToGitOpts(repoURL, token, branch, prefix string, files map[string][]byte, streamed map[string]string, opts Options) error {
	return backupFilesToGit(repoURL, token, branch, prefix, files, streamed, opts)
}

func backupFilesToGit(repoURL, token, branch, prefix string, files map[string][]byte, streamed map[string]string, opts Options) error {
	repoURL = strings.TrimSpace(repoURL)
	token = strings.TrimSpace(token)
	branch = strings.TrimSpace(branch)
	if repoURL == "" || token == "" {
		return fmt.Errorf("git backup destination not fully configured")
	}
	if branch == "" {
		branch = DefaultBranch
	}

	return WithPushLock(prefix, func() error {
		var lastErr error
		failures, races := 0, 0
		for failures < 3 && races < backupMaxRaceRetries {
			if err := backupFilesToGitOnce(repoURL, token, branch, prefix, files, streamed, failures+races > 0, opts); err != nil {
				lastErr = err
				if isPushRaceError(err) {
					races++
					logger.Info("gitbackup: prefix %q lost a push race to another product, rebuilding on the new tip, retry %d/%d err=%v", prefix, races, backupMaxRaceRetries, err)
					time.Sleep(pushRaceBackoff())
					continue
				}
				failures++
				logger.Info("gitbackup: prefix %q push attempt %d/3 failed, retrying err=%v", prefix, failures, err)
				time.Sleep(time.Duration(failures) * 2 * time.Second)
				continue
			}
			return nil
		}
		return annotateBackupPushError(prefix, lastErr)
	})
}

// annotateBackupPushError rewrites the two recurring, operator-actionable git
// push failures (bad/expired PAT, transport timeout on a large pack) into a
// message that says what to do.
const backupMaxRaceRetries = 10

// isPushRaceError also covers GitHub's "cannot lock ref ... is at X but expected
// Y": two pushes landing at once. Services with PrivateTmp do not share
// PushLockPath, so they rely on this retry alone.
func isPushRaceError(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "fetch first") || strings.Contains(m, "non-fast-forward") || strings.Contains(m, "cannot lock ref")
}

func pushRaceBackoff() time.Duration {
	return time.Duration(300+time.Now().UnixNano()%2200) * time.Millisecond
}

func annotateBackupPushError(prefix string, err error) error {
	if err == nil {
		return nil
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "Invalid username or token"),
		strings.Contains(s, "Password authentication is not supported"),
		strings.Contains(s, "authentication required"),
		strings.Contains(s, "HTTP 403"):
		return fmt.Errorf("prefix %q: git auth rejected - the backup git token is invalid or expired; rotate the PAT (repo scope) and save it: %w", prefix, err)
	case strings.Contains(s, "HTTP 408"),
		strings.Contains(s, "RPC failed"),
		strings.Contains(s, "unexpected disconnect"),
		strings.Contains(s, "the remote end hung up"):
		return fmt.Errorf("prefix %q: git push timed out sending the pack (HTTP 408 / sideband disconnect) - repo or uplink too slow for one push; retries on the next scheduled run: %w", prefix, err)
	}
	return fmt.Errorf("prefix %q: %w", prefix, err)
}

// Cmd runs one `git` subprocess for the backup push. homeDir holds a
// throwaway .gitconfig (see WriteHome) carrying the push credential and
// commit identity; GIT_CONFIG_NOSYSTEM + GIT_CONFIG_GLOBAL pin config to
// exactly that file. dir, when set, is the repo to run in (-C). stdin, when
// set, is fed to the command.
func Cmd(homeDir, dir string, stdin io.Reader, args ...string) (string, error) {
	return cmdRun(homeDir, dir, stdin, nil, args...)
}

func cmdWithEnv(homeDir, dir string, env []string, args ...string) (string, error) {
	return cmdRun(homeDir, dir, nil, env, args...)
}

func cmdRun(homeDir, dir string, stdin io.Reader, extra []string, args ...string) (string, error) {
	full := args
	if dir != "" {
		full = append([]string{"-C", dir}, args...)
	}
	cmd := exec.Command("git", full...)
	cmd.Env = append(append(os.Environ(),
		"HOME="+homeDir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+filepath.Join(homeDir, ".gitconfig"),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=/bin/true",
	), extra...)
	cmd.Stdin = stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// CmdToFile is Cmd for a command whose stdout is large or binary: it streams
// stdout straight to destPath rather than buffering it. destPath is removed
// if the command fails.
func CmdToFile(homeDir, dir, destPath string, args ...string) error {
	full := args
	if dir != "" {
		full = append([]string{"-C", dir}, args...)
	}
	f, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer f.Close()
	cmd := exec.Command("git", full...)
	cmd.Env = append(os.Environ(),
		"HOME="+homeDir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+filepath.Join(homeDir, ".gitconfig"),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=/bin/true",
	)
	cmd.Stdout = f
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		os.Remove(destPath)
		return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// WriteHome creates the throwaway HOME/.gitconfig the git subprocess uses.
// The push credential goes in as an http.<url>.extraheader so the token never
// appears in argv or in config git would share with any other repo.
func WriteHome(homeDir, repoURL, token string) error {
	if err := os.MkdirAll(homeDir, 0700); err != nil {
		return err
	}
	auth := base64.StdEncoding.EncodeToString([]byte(token + ":"))
	cfg := fmt.Sprintf("[user]\n\tname = %s\n\temail = backup@localhost\n"+
		"[http]\n\tversion = HTTP/1.1\n\tpostBuffer = 1048576000\n\tlowSpeedLimit = 1000\n\tlowSpeedTime = 600\n"+
		"[http %q]\n\textraheader = Authorization: Basic %s\n"+
		"[safe]\n\tdirectory = *\n",
		CommitAuthorName, repoURL, auth)
	return os.WriteFile(filepath.Join(homeDir, ".gitconfig"), []byte(cfg), 0600)
}

// PushLockPath is a host-wide advisory lock every control plane on the host
// takes around a git push, so pushes to the one shared repo/branch serialise
// instead of racing into a non-fast-forward.
const PushLockPath = "/tmp/saas-backup-git-push.lock"

// WithPushLock runs fn while holding PushLockPath. If the lock can't be taken
// it proceeds unlocked and leans on the retry loop.
func WithPushLock(prefix string, fn func() error) error {
	f, err := os.Open(PushLockPath)
	if os.IsNotExist(err) {
		f, err = os.OpenFile(PushLockPath, os.O_RDONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if os.IsExist(err) {
			f, err = os.Open(PushLockPath)
		}
	}
	if err != nil {
		logger.Warn("gitbackup: prefix %q could not open push lock %s (%v); proceeding without cross-process lock", prefix, PushLockPath, err)
		return fn()
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		logger.Warn("gitbackup: prefix %q could not acquire push lock (%v); proceeding without it", prefix, err)
		return fn()
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()
	return fn()
}

func backupFilesToGitOnce(repoURL, token, branch, prefix string, files map[string][]byte, streamed map[string]string, fullClone bool, opts Options) error {
	exact := opts.Exact
	tmpRoot, err := os.MkdirTemp("", "backup-push-*")
	if err != nil {
		return fmt.Errorf("create temp clone dir: %w", err)
	}
	defer os.RemoveAll(tmpRoot)

	homeDir := filepath.Join(tmpRoot, "home")
	repoDir := filepath.Join(tmpRoot, "repo")
	if err := WriteHome(homeDir, repoURL, token); err != nil {
		return fmt.Errorf("prepare git credentials: %w", err)
	}

	// --no-checkout: never a working tree; the tree is rebuilt from the index
	// via plumbing so no blob is written to disk.
	// --filter=blob:none: fetch commit + trees only; write-tree re-emits blob
	// hashes untouched, so repo history size stops affecting backup cost.
	cloneArgs := []string{"clone", "--single-branch", "--branch", branch,
		"--filter=blob:none", "--no-tags", "--no-checkout", repoURL, repoDir}
	_ = fullClone
	haveHead := true
	if _, err := Cmd(homeDir, "", nil, cloneArgs...); err != nil {
		logger.Info("gitbackup: clone failed (likely empty remote), starting a fresh repo err=%v", err)
		if err := os.MkdirAll(repoDir, 0700); err != nil {
			return err
		}
		if _, err := Cmd(homeDir, "", nil, "init", "-q", "-b", branch, repoDir); err != nil {
			return fmt.Errorf("init backup repo: %w", err)
		}
		if _, err := Cmd(homeDir, repoDir, nil, "remote", "add", "origin", repoURL); err != nil {
			return fmt.Errorf("set backup remote: %w", err)
		}
		haveHead = false
	}

	if haveHead {
		if _, err := Cmd(homeDir, repoDir, nil, "read-tree", "HEAD"); err != nil {
			return fmt.Errorf("read-tree: %w", err)
		}
	}

	repoPathFor := func(name string) string {
		return prefix + "/" + strings.TrimPrefix(strings.TrimPrefix(name, "./"), "/")
	}
	stageBlob := func(name string, r io.Reader, srcPath string) error {
		var sha string
		var err error
		if srcPath != "" {
			sha, err = Cmd(homeDir, repoDir, nil, "hash-object", "-w", "--no-filters", "--", srcPath)
		} else {
			sha, err = Cmd(homeDir, repoDir, r, "hash-object", "-w", "--no-filters", "--stdin")
		}
		if err != nil {
			return err
		}
		if _, err := Cmd(homeDir, repoDir, nil, "update-index", "--add", "--cacheinfo", "100644,"+sha+","+repoPathFor(name)); err != nil {
			return fmt.Errorf("update-index %s: %w", repoPathFor(name), err)
		}
		return nil
	}
	dropEntry := func(name string) {
		if _, err := Cmd(homeDir, repoDir, nil, "update-index", "--force-remove", repoPathFor(name)); err != nil {
			logger.Warn("gitbackup: prefix %q could not drop index entry %s: %v", prefix, name, err)
		}
	}

	existing := map[string]bool{}
	pendingHashes := map[string]string{}
	enc := opts.Encrypt
	if enc != nil && haveHead {
		listed, err := Cmd(homeDir, repoDir, nil, "ls-files", "-z", "--", prefix+"/")
		if err != nil {
			return fmt.Errorf("list existing backup entries under %s/: %w", prefix, err)
		}
		for _, e := range strings.Split(listed, "\x00") {
			if e = strings.TrimSpace(e); e != "" {
				existing[e] = true
			}
		}
	}
	kept := map[string]bool{}

	stageItem := func(name string, data []byte, srcPath string) error {
		var size int64
		if srcPath != "" {
			fi, err := os.Stat(srcPath)
			if err != nil {
				return fmt.Errorf("stat %s: %w", srcPath, err)
			}
			size = fi.Size()
		} else {
			size = int64(len(data))
		}
		if enc == nil || enc.Want == nil || !enc.Want(name, size) {
			kept[repoPathFor(name)] = true
			if srcPath != "" {
				return stageBlob(name, nil, srcPath)
			}
			return stageBlob(name, bytes.NewReader(data), "")
		}
		var sum string
		var err error
		if srcPath != "" {
			sum, err = hashFile(srcPath)
		} else {
			sum = hashBytes(data)
		}
		if err != nil {
			return fmt.Errorf("hash %s: %w", name, err)
		}
		encName := name + EncryptedSuffix
		kept[repoPathFor(encName)] = true
		hkey := repoPathFor(name)
		if enc.Hashes != nil && existing[repoPathFor(encName)] {
			if old, gerr := enc.Hashes.Get(hkey); gerr != nil {
				logger.Warn("gitbackup: prefix %q reading stored hash for %s failed, re-encrypting: %v", prefix, name, gerr)
			} else if old == sum {
				dropEntry(name)
				return nil
			}
		}
		encPath := filepath.Join(tmpRoot, fmt.Sprintf("enc-%d", len(pendingHashes)))
		var src io.Reader
		if srcPath != "" {
			f, err := os.Open(srcPath)
			if err != nil {
				return fmt.Errorf("open %s: %w", srcPath, err)
			}
			defer f.Close()
			src = f
		} else {
			src = bytes.NewReader(data)
		}
		if err := enc.encrypt(src, encPath); err != nil {
			return fmt.Errorf("encrypt %s: %w", name, err)
		}
		if err := stageBlob(encName, nil, encPath); err != nil {
			return err
		}
		dropEntry(name)
		pendingHashes[hkey] = sum
		return nil
	}

	for name, data := range files {
		if _, alsoStreamed := streamed[name]; alsoStreamed {
			continue
		}
		if data == nil {
			dropEntry(name)
			dropEntry(name + EncryptedSuffix)
			continue
		}
		if err := stageItem(name, data, ""); err != nil {
			return err
		}
	}
	for name, srcPath := range streamed {
		if strings.TrimSpace(srcPath) == "" {
			dropEntry(name)
			dropEntry(name + EncryptedSuffix)
			continue
		}
		if err := stageItem(name, nil, srcPath); err != nil {
			return err
		}
	}

	if exact && haveHead {
		listed, err := Cmd(homeDir, repoDir, nil, "ls-files", "-z", "--", prefix+"/")
		if err != nil {
			return fmt.Errorf("list existing backup entries under %s/: %w", prefix, err)
		}
		for _, entry := range strings.Split(listed, "\x00") {
			entry = strings.TrimSpace(entry)
			if entry == "" || kept[entry] {
				continue
			}
			rel := strings.TrimSuffix(strings.TrimPrefix(entry, prefix+"/"), EncryptedSuffix)
			protected := false
			for _, p := range opts.Protect {
				if strings.HasPrefix(rel, p) {
					protected = true
					break
				}
			}
			if protected {
				continue
			}
			if _, err := Cmd(homeDir, repoDir, nil, "update-index", "--force-remove", "--", entry); err != nil {
				return fmt.Errorf("remove retired backup entry %s: %w", entry, err)
			}
			logger.Info("gitbackup: removed retired entry %s", entry)
		}
	}

	newTree, err := Cmd(homeDir, repoDir, nil, "write-tree")
	if err != nil {
		return fmt.Errorf("write-tree: %w", err)
	}
	if haveHead {
		oldTree, err := Cmd(homeDir, repoDir, nil, "rev-parse", "HEAD^{tree}")
		if err != nil {
			return fmt.Errorf("rev-parse HEAD tree: %w", err)
		}
		if oldTree == newTree {
			recordPendingHashes(enc, prefix, pendingHashes)
			return nil
		}
	}

	msg := fmt.Sprintf("backup: %s %s", prefix, time.Now().UTC().Format(time.RFC3339))
	commitArgs := []string{"commit-tree", newTree, "-m", msg}
	if haveHead {
		commitArgs = append(commitArgs, "-p", "HEAD")
	}
	commit, err := Cmd(homeDir, repoDir, nil, commitArgs...)
	if err != nil {
		return fmt.Errorf("commit-tree: %w", err)
	}
	if _, err := Cmd(homeDir, repoDir, nil, "update-ref", "refs/heads/"+branch, commit); err != nil {
		return fmt.Errorf("update-ref: %w", err)
	}
	if _, err := Cmd(homeDir, repoDir, nil, "push", "origin", "refs/heads/"+branch+":refs/heads/"+branch); err != nil {
		return fmt.Errorf("push: %w", err)
	}
	recordPendingHashes(enc, prefix, pendingHashes)
	return nil
}

func recordPendingHashes(enc *Encryptor, prefix string, pending map[string]string) {
	if enc == nil || enc.Hashes == nil {
		return
	}
	for k, v := range pending {
		if err := enc.Hashes.Set(k, v); err != nil {
			logger.Error("gitbackup: prefix %q pushed %s but saving its hash failed, it will be re-encrypted next run: %v", prefix, k, err)
		}
	}
}

// FetchFilesFromGit is the read side of BackupFilesToGit - disaster-recovery
// and migration tooling pulls a prefixed folder's contents back out of the
// hosted backup repo. names, if non-empty, limits the read to those
// filenames within prefix/.
func FetchFilesFromGit(repoURL, token, branch, prefix string, names []string) (map[string][]byte, error) {
	repoURL = strings.TrimSpace(repoURL)
	token = strings.TrimSpace(token)
	branch = strings.TrimSpace(branch)
	if repoURL == "" || token == "" {
		return nil, fmt.Errorf("git backup destination not configured")
	}
	if branch == "" {
		branch = DefaultBranch
	}

	tmpRoot, err := os.MkdirTemp("", "backup-restore-*")
	if err != nil {
		return nil, fmt.Errorf("create temp clone dir: %w", err)
	}
	defer os.RemoveAll(tmpRoot)

	homeDir := filepath.Join(tmpRoot, "home")
	repoDir := filepath.Join(tmpRoot, "repo")
	if err := WriteHome(homeDir, repoURL, token); err != nil {
		return nil, fmt.Errorf("prepare git credentials: %w", err)
	}

	if _, err := Cmd(homeDir, "", nil,
		"clone", "--single-branch", "--branch", branch, "--depth", "1", "--no-tags",
		repoURL, repoDir); err != nil {
		return nil, fmt.Errorf("clone backup repo: %w", err)
	}

	sourceDir := filepath.Join(repoDir, prefix)
	entries, err := os.ReadDir(sourceDir)
	if err != nil {
		return nil, fmt.Errorf("read %s from backup repo: %w", prefix, err)
	}

	wanted := map[string]bool{}
	for _, n := range names {
		wanted[n] = true
	}

	out := map[string][]byte{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if len(wanted) > 0 && !wanted[entry.Name()] {
			continue
		}
		data, err := os.ReadFile(filepath.Join(sourceDir, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", entry.Name(), err)
		}
		out[entry.Name()] = data
	}
	return out, nil
}

// FetchTreeFromGit reads every file under prefix/ of the backup repo,
// recursively, keyed by path relative to prefix.
func FetchTreeFromGit(repoURL, token, branch, prefix string) (map[string][]byte, error) {
	repoURL = strings.TrimSpace(repoURL)
	token = strings.TrimSpace(token)
	branch = strings.TrimSpace(branch)
	if repoURL == "" || token == "" {
		return nil, fmt.Errorf("git backup destination not configured")
	}
	if branch == "" {
		branch = DefaultBranch
	}
	tmpRoot, err := os.MkdirTemp("", "backup-restore-*")
	if err != nil {
		return nil, fmt.Errorf("create temp clone dir: %w", err)
	}
	defer os.RemoveAll(tmpRoot)
	homeDir := filepath.Join(tmpRoot, "home")
	repoDir := filepath.Join(tmpRoot, "repo")
	if err := WriteHome(homeDir, repoURL, token); err != nil {
		return nil, fmt.Errorf("prepare git credentials: %w", err)
	}
	if _, err := Cmd(homeDir, "", nil, "clone", "--single-branch", "--branch", branch, "--depth", "1", "--no-tags", repoURL, repoDir); err != nil {
		return nil, fmt.Errorf("clone backup repo: %w", err)
	}
	root := filepath.Join(repoDir, prefix)
	out := map[string][]byte{}
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return fmt.Errorf("read %s: %w", rel, rerr)
		}
		out[rel] = data
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read %s from backup repo: %w", prefix, err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no files under %s in the backup repo", prefix)
	}
	return out, nil
}
