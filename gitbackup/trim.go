package gitbackup

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const (
	trimDailyDays  = 30
	trimWeeklyDays = 30 + 183
)

type histCommit struct {
	sha, tree, parent string
	when              time.Time
	env               []string
	subject           string
}

func trimBucket(c histCommit, now time.Time) string {
	age := now.Sub(c.when)
	t := c.when.UTC()
	switch {
	case age <= trimDailyDays*24*time.Hour:
		return "d" + t.Format("2006-01-02")
	case age <= trimWeeklyDays*24*time.Hour:
		y, w := t.ISOWeek()
		return fmt.Sprintf("w%d-%02d", y, w)
	default:
		return "m" + t.Format("2006-01")
	}
}

// TrimKeep returns the indexes (oldest first) of the commits that survive the
// retention policy: the newest commit of every day for 30 days, of every week
// for the next 6 months, and of every month beyond that. The tip always stays.
// commits is ordered oldest first.
func TrimKeep(commits []histCommit, now time.Time) []int {
	newest := map[string]int{}
	for i, c := range commits {
		newest[trimBucket(c, now)] = i
	}
	keep := make([]int, 0, len(newest))
	for _, i := range newest {
		keep = append(keep, i)
	}
	sort.Ints(keep)
	return keep
}

// TrimHistory rewrites the branch so only the commits TrimKeep selects remain,
// each keeping its tree, author, committer and date, then force-pushes with a
// lease on the tip it read, so a concurrent push makes it fail harmlessly and
// the next run try again. Returns how many commits were dropped.
func TrimHistory(repoURL, token, branch string, now time.Time) (int, error) {
	repoURL, token, branch = strings.TrimSpace(repoURL), strings.TrimSpace(token), strings.TrimSpace(branch)
	if repoURL == "" || token == "" {
		return 0, fmt.Errorf("git backup destination not fully configured")
	}
	if branch == "" {
		branch = DefaultBranch
	}
	dropped := 0
	err := WithPushLock("history-trim", func() error {
		tmpRoot, err := os.MkdirTemp("", "backup-trim-*")
		if err != nil {
			return fmt.Errorf("create temp dir: %w", err)
		}
		defer os.RemoveAll(tmpRoot)
		homeDir := filepath.Join(tmpRoot, "home")
		repoDir := filepath.Join(tmpRoot, "repo")
		if err := WriteHome(homeDir, repoURL, token); err != nil {
			return fmt.Errorf("prepare git credentials: %w", err)
		}
		if _, err := Cmd(homeDir, "", nil, "clone", "--single-branch", "--branch", branch,
			"--filter=blob:none", "--no-tags", "--no-checkout", repoURL, repoDir); err != nil {
			return fmt.Errorf("clone for history trim: %w", err)
		}
		out, err := Cmd(homeDir, repoDir, nil, "log", "--reverse", "--first-parent",
			"--format=%H%x1f%T%x1f%ct%x1f%an%x1f%ae%x1f%aI%x1f%cn%x1f%ce%x1f%cI%x1f%s", "refs/heads/"+branch)
		if err != nil {
			return fmt.Errorf("read history: %w", err)
		}
		var commits []histCommit
		for _, line := range strings.Split(out, "\n") {
			f := strings.Split(line, "\x1f")
			if len(f) != 10 {
				continue
			}
			ts, perr := strconv.ParseInt(f[2], 10, 64)
			if perr != nil {
				return fmt.Errorf("bad commit time %q: %w", f[2], perr)
			}
			commits = append(commits, histCommit{sha: f[0], tree: f[1], when: time.Unix(ts, 0), subject: f[9],
				env: []string{"GIT_AUTHOR_NAME=" + f[3], "GIT_AUTHOR_EMAIL=" + f[4], "GIT_AUTHOR_DATE=" + f[5],
					"GIT_COMMITTER_NAME=" + f[6], "GIT_COMMITTER_EMAIL=" + f[7], "GIT_COMMITTER_DATE=" + f[8]}})
		}
		if len(commits) == 0 {
			return fmt.Errorf("no commits found on %s", branch)
		}
		keep := TrimKeep(commits, now)
		dropped = len(commits) - len(keep)
		if dropped == 0 {
			return nil
		}
		tip := commits[len(commits)-1].sha
		parent := ""
		var newTip string
		for _, i := range keep {
			c := commits[i]
			args := []string{"commit-tree", c.tree, "-m", c.subject}
			if parent != "" {
				args = append(args, "-p", parent)
			}
			sha, err := cmdWithEnv(homeDir, repoDir, c.env, args...)
			if err != nil {
				return fmt.Errorf("rebuild commit %s: %w", c.sha, err)
			}
			parent, newTip = sha, sha
		}
		if _, err := Cmd(homeDir, repoDir, nil, "push",
			"--force-with-lease=refs/heads/"+branch+":"+tip, "origin", newTip+":refs/heads/"+branch); err != nil {
			return fmt.Errorf("push trimmed history: %w", err)
		}
		logger.Info("gitbackup: trimmed history of %s on %s: kept %d of %d commits", repoURL, branch, len(keep), len(commits))
		return nil
	})
	if err != nil {
		return 0, err
	}
	return dropped, nil
}
