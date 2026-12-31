package worker

// The token of the session app (ADR 0015). A job that carries one acts on
// GitHub with it and with no login of the machine, in the git and gh commands of
// the worker and of the session. It lives in files outside every worktree,
// which are rewritten when the worker gets a new one and go with the session.
// It is never in an environment, an argument, a log or a result.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/GravionLabs/partition/internal/protocol"
)

const (
	// tokenDirPrefix starts the directory of a token, followed by the process
	// that made it.
	tokenDirPrefix = "partition-token-"
	// tokenUser is the user name GitHub takes a token of an app under.
	tokenUser = "x-access-token"
	// redactedToken stands where a token of the job was.
	redactedToken = "[redacted]"
)

// credential is the token of one job. A nil one is a job without a token, which
// runs with the logins of the machine; its methods change nothing.
type credential struct {
	dir  string
	host string
	repo string

	mu      sync.Mutex
	expires time.Time
	// tokens are all the job ever had, to keep them out of what is sent.
	tokens []string

	// rewrites are the URLs that go over https with the token, and systemFile
	// the system config of git (sessiontokengit.go).
	rewrites   []rewrite
	systemFile string
}

type credentialKey struct{}

// withCredential has every git and gh command under ctx use c.
func withCredential(ctx context.Context, c *credential) context.Context {
	if c == nil {
		return ctx
	}
	return context.WithValue(ctx, credentialKey{}, c)
}

func credentialOf(ctx context.Context) *credential {
	c, _ := ctx.Value(credentialKey{}).(*credential)
	return c
}

// credential writes the token of a job into a directory of its own, which only
// this user reads. close removes it.
func (r *repositories) credential(repo string, token protocol.SessionToken) (*credential, error) {
	host := os.Getenv("GH_HOST")
	if host == "" {
		host = "github.com"
	}
	// Under the lock, so that no sweep sees the directory before it is active.
	r.mu.Lock()
	dir, err := os.MkdirTemp("", tokenDirPrefix+strconv.Itoa(os.Getpid())+"-")
	if err == nil {
		if r.active == nil {
			r.locks, r.active = map[string]*sync.Mutex{}, map[string]bool{}
		}
		r.active[dir] = true
	}
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	c := &credential{dir: dir, host: host, repo: repo}
	// Without the version gh would rewrite the files for several accounts.
	err = writeSecret(dir, "config.yml", "version: \"1\"\ngit_protocol: https\n")
	if err == nil {
		err = c.set(token)
	}
	if err == nil {
		err = r.readGitConfig(c)
	}
	if err != nil {
		r.drop(c)
		return nil, err
	}
	return c, nil
}

// drop removes the files of a token.
func (r *repositories) drop(c *credential) {
	if c == nil {
		return
	}
	if err := os.RemoveAll(c.dir); err != nil {
		r.log.Warn("token files not removed", "directory", c.dir, "error", err)
	}
	r.setActive(c.dir, false)
}

// sweepTokens removes the token files a worker left that died or crashed: those
// of a process that is gone, and those of this one that no job uses, as after
// an exchange of the binary.
func (r *repositories) sweepTokens() {
	found, _ := filepath.Glob(filepath.Join(os.TempDir(), tokenDirPrefix+"*"))
	for _, dir := range found {
		owner, _, _ := strings.Cut(strings.TrimPrefix(filepath.Base(dir), tokenDirPrefix), "-")
		pid, err := strconv.Atoi(owner)
		if err != nil || pid != os.Getpid() && alive(pid) || pid == os.Getpid() && r.isActive(dir) {
			continue
		}
		// One of another user of the machine cannot be removed, and is not ours.
		if err := os.RemoveAll(dir); err != nil && !errors.Is(err, fs.ErrPermission) {
			r.log.Warn("token files not removed", "directory", dir, "error", err)
		}
	}
}

// writeSecret replaces the file name in dir at once, with mode 0600.
func writeSecret(dir, name, content string) error {
	f, err := os.CreateTemp(dir, "new-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.WriteString(content)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}

// set takes a new token: gh reads it from hosts.yml and the credential helper
// of git from token, each with every command.
func (c *credential) set(t protocol.SessionToken) error {
	// The error names no part of the token.
	if t.Token == "" || strings.ContainsFunc(t.Token, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return errors.New("the token of the job is not one word")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tokens = append(c.tokens, t.Token)
	hosts := fmt.Sprintf("%s:\n    oauth_token: %s\n    user: %s\n    git_protocol: https\n",
		c.host, strconv.Quote(t.Token), tokenUser)
	if err := writeSecret(c.dir, "hosts.yml", hosts); err != nil {
		return err
	}
	if err := writeSecret(c.dir, "token", t.Token+"\n"+strconv.FormatInt(t.ExpiresAt.Unix(), 10)+"\n"); err != nil {
		return err
	}
	c.expires = t.ExpiresAt
	return nil
}

func (c *credential) until() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.expires
}

// clean replaces every token of the job in data.
func (c *credential) clean(data []byte) []byte {
	if c == nil {
		return data
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range c.tokens {
		data = bytes.ReplaceAll(data, []byte(t), []byte(redactedToken))
	}
	return data
}

// helper is the credential helper of git. It reads the token with every call,
// and waits while the one there has ended: a push waits for the next token.
// Without the file it says that nothing else is to be asked.
func (c *credential) helper() string {
	file := "'" + strings.ReplaceAll(filepath.Join(c.dir, "token"), "'", `'\''`) + "'"
	return `!f() { test "$1" = get || return 0; while :; do ` +
		`{ read -r t && read -r u; } 2>/dev/null <` + file + ` || { echo quit=1; return 0; }; ` +
		`test "$(date +%s)" -lt "$u" && break; sleep 1; done; ` +
		`printf 'username=` + tokenUser + `\npassword=%s\n' "$t"; }; f`
}

// config are the entries of git's config that leave the token as the only login
// for GitHub. They go after all others.
func (c *credential) config() [][2]string {
	base := "https://" + c.host
	named := "https://" + tokenUser + "@" + c.host
	entries := [][2]string{{"credential.helper", ""}, {"http.extraHeader", ""}}
	// Of the entries for a URL git takes the most specific ones, so these are
	// reset from the host down to the repository with the user.
	for _, url := range []string{
		base, base + "/" + c.repo, base + "/" + c.repo + ".git",
		named, named + "/" + c.repo, named + "/" + c.repo + ".git",
	} {
		entries = append(entries,
			[2]string{"credential." + url + ".helper", ""},
			[2]string{"credential." + url + ".helper", c.helper()},
			[2]string{"http." + url + ".extraHeader", ""},
			// The first request has the token already. The curl of macOS would
			// send the password of ~/.netrc with one that has only the user.
			[2]string{"http." + url + ".proactiveAuth", "basic"})
	}
	// A URL over http that no rewrite matched, as of an unusual spelling of the
	// host, ends before its first request: neither the token nor a password of
	// ~/.netrc goes out in the clear.
	plain := "http://" + c.host
	return append(entries,
		[2]string{"credential." + plain + ".helper", ""},
		[2]string{"credential." + plain + ".helper", "!echo quit=1; :"},
		[2]string{"http." + plain + ".proactiveAuth", "basic"})
}

// loginNames are the variables through which git and gh find a login of the
// machine, or another config than the one of the job.
var loginNames = []string{
	"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_CONFIG_DIR",
	"SSH_AUTH_SOCK", "SSH_ASKPASS", "GIT_ASKPASS", "GIT_SSH", "GIT_SSH_COMMAND", "GIT_CONFIG_PARAMETERS",
}

// apply returns env for a command of the job: without the logins of the
// machine, and with the token as the login of git and gh.
func (c *credential) apply(env []string) []string {
	if c == nil {
		return env
	}
	count := 0
	system, noSystem := c.systemFile, ""
	out := make([]string, 0, len(env))
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		switch name {
		case "GIT_CONFIG_COUNT":
			count, _ = strconv.Atoi(value)
			count = max(count, 0)
		case "GIT_CONFIG_SYSTEM":
			system = value
		case "GIT_CONFIG_NOSYSTEM":
			noSystem = value
		default:
			if !slices.Contains(loginNames, name) {
				out = append(out, entry)
			}
		}
	}
	out = append(out, c.systemConfig(system, noSystem)...)
	// An empty askpass asks nobody, and no key of SSH is used.
	out = append(out, "GH_CONFIG_DIR="+c.dir, "GIT_ASKPASS=", "GIT_SSH_COMMAND=false", "GIT_TERMINAL_PROMPT=0")
	for _, e := range c.config() {
		n := strconv.Itoa(count)
		out = append(out, "GIT_CONFIG_KEY_"+n+"="+e[0], "GIT_CONFIG_VALUE_"+n+"="+e[1])
		count++
	}
	return append(out, "GIT_CONFIG_COUNT="+strconv.Itoa(count))
}

// renewToken gets a new token before the one of the job ends, for as long as
// stop is open and the lease holds. A failure ends nothing: it is asked again.
func (w *Worker) renewToken(stop <-chan struct{}, l *lease, job string, c *credential, log *slog.Logger) {
	// The time is looked at often, as a timer does not run while a machine
	// sleeps.
	tick := time.NewTicker(w.timing.retry)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		if time.Until(c.until()) > w.timing.tokenMargin {
			continue
		}
		var resp protocol.TokenResponse
		err := l.send(protocol.PathToken, &protocol.TokenRequest{Header: header, Lease: l.ref, JobID: job},
			&resp, func() protocol.LeaseStatus { return resp.Status })
		switch {
		case errors.Is(err, errLeaseLost):
			return
		case err == nil && resp.GitHubToken == nil:
			err = errors.New("the answer has no token")
		case err == nil:
			err = c.set(*resp.GitHubToken)
		}
		if err != nil {
			log.Warn("no new GitHub token, asked again", "error", err)
		}
	}
}

// ownLogin fails when the URL of origin brings a login of its own, which git
// would use in place of the token.
func (r *repositories) ownLogin(ctx context.Context, clone string) error {
	for _, args := range [][]string{{"remote", "get-url", "--all", "origin"}, {"remote", "get-url", "--push", "--all", "origin"}} {
		out, err := r.in(ctx, clone, args...)
		if err != nil {
			return err
		}
		for url := range strings.Lines(out) {
			scheme, rest, ok := strings.Cut(strings.TrimSpace(url), "://")
			if !ok || scheme != "http" && scheme != "https" {
				continue
			}
			authority, _, _ := strings.Cut(rest, "/")
			if i := strings.LastIndex(authority, "@"); i >= 0 && authority[:i] != tokenUser {
				// The URL is not named: it holds the login.
				return errors.New("remove the user and password from the URL of origin")
			}
		}
	}
	return nil
}
