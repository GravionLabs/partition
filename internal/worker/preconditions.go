package worker

// The preconditions for fenced sessions on this machine (ADR 0015,
// docs/worker.md): partition worker --check prints them, and a running worker
// sends them with its registration. A check reads and changes nothing, and its
// reason names no token and no path of a key.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

const (
	// preconditionTime bounds all checks together, so that the trial of an
	// exchange, which has 30 seconds, does not end over them.
	preconditionTime = 10 * time.Second
	// maxCheckedRepositories bounds the requests to GitHub.
	maxCheckedRepositories = 50
)

// Fence says what the checks need beyond the configuration.
type Fence struct {
	// DispatcherDir is the directory of the dispatcher, empty when none is
	// named.
	DispatcherDir string
	// gh is the program, "gh" when empty.
	gh string
}

// Preconditions makes the three checks for the paths and shares of the file.
func (c Config) Preconditions(ctx context.Context, fence Fence) []protocol.Precondition {
	return c.preconditions(ctx, fence, c.fromFile())
}

func (c Config) preconditions(ctx context.Context, fence Fence, in inForce) []protocol.Precondition {
	ctx, cancel := context.WithTimeout(ctx, preconditionTime)
	defer cancel()
	// A session gets these variables, so these decide which login it has.
	env, _ := c.Inherit.split(os.Environ())
	gh := ghReader{program: fence.gh, env: append(env, "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")}
	if gh.program == "" {
		gh.program = "gh"
	}
	login, mark := gh.check(ctx, in.places.Repositories, in.shares)
	out := []protocol.Precondition{login, mark, checkDispatcher(hostSystem(), fence.DispatcherDir, os.LookupEnv)}
	for i := range out {
		if r := []rune(out[i].Reason); len(r) > protocol.MaxPreconditionReason {
			out[i].Reason = string(r[:protocol.MaxPreconditionReason])
		}
	}
	return out
}

func precondition(check, result, reason string) protocol.Precondition {
	return protocol.Precondition{Check: check, Result: result, Reason: reason}
}

// ghReader asks GitHub as the gh of a session would, with GET requests only.
type ghReader struct {
	program string
	env     []string
}

var (
	errNoLogin  = errors.New("no login")
	errAppToken = errors.New("the token of an app")
	errNotFound = errors.New("not found")
)

// get reads one path of the API into answer. No error holds what gh wrote: it
// may name a token.
func (g ghReader) get(ctx context.Context, path string, answer any) error {
	cmd := exec.CommandContext(ctx, g.program, "api", "--method", "GET", path)
	cmd.Env = g.env
	cmd.WaitDelay = time.Second
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		switch said := stderr.String(); {
		case ctx.Err() != nil:
			return errors.New("GitHub did not answer in time")
		case errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist):
			return errors.New("gh is not installed or not on the PATH")
		// gh ends with 4 when it needs a login.
		case errors.As(err, &exit) && exit.ExitCode() == 4:
			return errNoLogin
		case strings.Contains(said, "Resource not accessible by integration"):
			return errAppToken
		case strings.Contains(said, "HTTP 404"):
			return errNotFound
		case strings.Contains(said, "HTTP 401"):
			return errors.New("GitHub refused the token of gh")
		}
		return errors.New("gh could not read from GitHub")
	}
	if err := json.Unmarshal(out, answer); err != nil {
		return errors.New("the answer of gh could not be read")
	}
	return nil
}

// check makes the two checks of the login of gh.
func (g ghReader) check(ctx context.Context, template string, shares []Share) (admin, mark protocol.Precondition) {
	both := func(result, adminReason, markReason string) (protocol.Precondition, protocol.Precondition) {
		return precondition(protocol.PreconditionLogin, result, adminReason),
			precondition(protocol.PreconditionReadyMark, result, markReason)
	}
	var user struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	}
	err := g.get(ctx, "user", &user)
	switch {
	case errors.Is(err, errNoLogin):
		return both(protocol.HoldsYes, "gh has no login", "gh has no login of a person")
	case errors.Is(err, errAppToken) || err == nil && user.Type == "Bot":
		return both(protocol.HoldsYes, "gh acts as an app, not as a person", "gh has no login of a person")
	case err != nil:
		return both(protocol.HoldsUnknown, err.Error(), err.Error())
	case user.Login == "":
		return both(protocol.HoldsUnknown, "gh named no login", "gh named no login")
	}
	repos, err := workedOn(template, shares)
	if err != nil {
		reason := "the clones could not be listed"
		return both(protocol.HoldsUnknown, reason, reason)
	}
	if len(repos) == 0 {
		reason := "no repository to check: no clone and no share yet"
		return both(protocol.HoldsUnknown, reason, reason)
	}
	var owned, writable string
	var unread string
	for i, repo := range repos {
		if i == maxCheckedRepositories {
			unread = fmt.Sprintf("only %d of %d repositories were checked", i, len(repos))
			break
		}
		var answer struct {
			Permissions struct {
				Admin    bool `json:"admin"`
				Maintain bool `json:"maintain"`
				Push     bool `json:"push"`
			} `json:"permissions"`
		}
		switch err := g.get(ctx, "repos/"+repo, &answer); {
		// A login that does not see a repository has no access to it.
		case errors.Is(err, errNotFound):
			continue
		case err != nil:
			unread = fmt.Sprintf("%s could not be read: %v", repo, err)
			continue
		}
		p := answer.Permissions
		if p.Admin && owned == "" {
			owned = repo
		}
		if (p.Admin || p.Maintain || p.Push) && writable == "" {
			writable = repo
		}
	}
	judge := func(check, found, foundReason, noneReason string) protocol.Precondition {
		switch {
		case found != "":
			return precondition(check, protocol.HoldsNo, foundReason)
		case unread != "":
			return precondition(check, protocol.HoldsUnknown, unread)
		}
		return precondition(check, protocol.HoldsYes, noneReason)
	}
	return judge(protocol.PreconditionLogin, owned,
			fmt.Sprintf("%s is an owner or admin of %s", user.Login, owned),
			fmt.Sprintf("%s is no owner or admin of the %d checked", user.Login, len(repos))),
		judge(protocol.PreconditionReadyMark, writable,
			fmt.Sprintf("%s may write to %s, so its ready mark counts", user.Login, writable),
			fmt.Sprintf("%s has no write access to the %d checked", user.Login, len(repos)))
}

var repoPlaceholder = regexp.MustCompile(`\{(owner|repo)\}`)

// workedOn names the repositories the worker works on: those of the shares and
// those it has a clone of where template says clones are.
func workedOn(template string, shares []Share) ([]string, error) {
	found := map[string]string{}
	add := func(name string) {
		if repoPattern.MatchString(name) {
			found[strings.ToLower(name)] = name
		}
	}
	for _, s := range shares {
		add(s.Repo)
	}
	var glob, pattern strings.Builder
	var keys []string
	rest := template
	literal := func(text string) {
		for _, r := range text {
			if strings.ContainsRune(`*?[\`, r) {
				glob.WriteByte('\\')
			}
			glob.WriteRune(r)
		}
		pattern.WriteString(regexp.QuoteMeta(text))
	}
	for _, at := range repoPlaceholder.FindAllStringSubmatchIndex(template, -1) {
		literal(template[len(template)-len(rest) : at[0]])
		keys = append(keys, template[at[2]:at[3]])
		glob.WriteByte('*')
		pattern.WriteString(`([^/]+)`)
		rest = template[at[1]:]
	}
	literal(rest)
	if len(keys) > 0 {
		match, err := regexp.Compile("^" + pattern.String() + "$")
		if err != nil {
			return nil, err
		}
		paths, err := filepath.Glob(glob.String())
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
				continue
			}
			parts := match.FindStringSubmatch(filepath.Clean(path))
			if parts == nil {
				continue
			}
			named := map[string]string{}
			for i, key := range keys {
				named[key] = parts[i+1]
			}
			add(named["owner"] + "/" + named["repo"])
		}
	}
	var out []string
	for _, name := range found {
		out = append(out, name)
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return out, nil
}

// fenceReport holds the last checks of a running worker.
type fenceReport struct {
	mu   sync.Mutex
	last []protocol.Precondition
}

func (f *fenceReport) results() []protocol.Precondition {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.last)
}

// take stores next and reports whether it differs from the results before.
func (f *fenceReport) take(next []protocol.Precondition) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	same := slices.Equal(f.last, next)
	f.last = next
	return !same
}

// startChecking checks after ready is closed and then at its interval, and has
// the worker register again when a result changed. The returned function ends
// it and waits for a check that runs.
func (w *Worker) startChecking(ctx context.Context, ready <-chan struct{}) (stop func()) {
	if w.fence == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	var checking sync.WaitGroup
	checking.Go(func() {
		select {
		case <-ctx.Done():
			return
		case <-ready:
		}
		for {
			next := w.config.preconditions(ctx, *w.fence, w.inForce())
			// A check that was ended says nothing.
			if ctx.Err() != nil {
				return
			}
			if w.preconditions.take(next) {
				signalOn(w.settings.changed)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(w.timing.recheck):
			}
		}
	})
	return func() {
		cancel()
		checking.Wait()
	}
}
