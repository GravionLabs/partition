package github

// The reconcile reader can take its candidate issues from the copy of
// GravionLabs/pinax. The copy only rules candidates out: every event follows a
// live read of the item.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// pinaxTimeout bounds one call; the first one copies the whole repository.
	pinaxTimeout = 2 * time.Minute
	// pinaxMaxAge in seconds keeps list from refreshing again after refresh.
	pinaxMaxAge = 3600
	// maxReason bounds what stderr of pinax adds to an error.
	maxReason = 4 << 10
)

// pinaxEnv are the variables the child takes over from the dispatcher. It gets
// no other one, so no secret of the dispatcher reaches it.
var pinaxEnv = []string{
	"PATH", "HOME", "USERPROFILE", "SystemRoot", "TMPDIR", "TMP", "TEMP",
	"SSL_CERT_FILE", "SSL_CERT_DIR",
	"ALL_PROXY", "all_proxy", "HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy",
}

// Pinax says how to run the pinax on PATH.
type Pinax struct {
	// Dir holds the state and the configuration of the child, apart from those
	// of the person on the machine. Required.
	Dir string
	// Timeout bounds one call; zero is pinaxTimeout.
	Timeout time.Duration
	// maxOutput bounds stdout of one call; zero is maxAnswer.
	maxOutput int
}

// UsePinax makes the item part of a reconcile take its candidates from pinax.
// It is called before the first reconcile.
func (s *Source) UsePinax(p Pinax) error {
	if !filepath.IsAbs(p.Dir) {
		return errors.New("github: pinax needs an absolute directory")
	}
	if p.Timeout == 0 {
		p.Timeout = pinaxTimeout
	}
	if p.maxOutput == 0 {
		p.maxOutput = maxAnswer
	}
	s.pinax = &p
	return nil
}

// refreshAnswer is the output of pinax refresh --json.
type refreshAnswer struct {
	Outcome       string `json:"outcome"`
	RESTCalls     *int   `json:"rest_calls"`
	GraphQLPoints *int   `json:"graphql_points"`
}

// listedIssue is one issue of pinax list --json.
type listedIssue struct {
	Number    int      `json:"number"`
	Labels    []string `json:"labels"`
	BlockedBy []struct {
		// State is open, closed or, when no copy knows it, null.
		State string `json:"state"`
	} `json:"blocked_by"`
}

// held reports whether the copy shows an open blocker. An unknown one does not
// count: the live read decides.
func (i listedIssue) held() bool {
	for _, b := range i.BlockedBy {
		if b.State == "open" {
			return true
		}
	}
	return false
}

// copyCandidates refreshes the copy of repo and returns the open issues with its
// accept label and without an open blocker.
func (s *Source) copyCandidates(ctx context.Context, repo string) (map[int]bool, error) {
	token, err := s.client.token(ctx, repo, scopeRead)
	if err != nil {
		return nil, err
	}

	var refresh refreshAnswer
	if err := s.pinax.run(ctx, token, &refresh, "refresh", "--repo", repo, "--json"); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"skipped", "incremental", "full"}, refresh.Outcome) ||
		refresh.RESTCalls == nil || refresh.GraphQLPoints == nil {
		return nil, errors.New("github: pinax refresh: the answer is not the expected JSON")
	}
	s.logger.Info("pinax refresh", "repo", repo, "outcome", refresh.Outcome,
		"rest_calls", *refresh.RESTCalls, "graphql_points", *refresh.GraphQLPoints)

	var listed struct {
		Result []listedIssue `json:"result"`
	}
	err = s.pinax.run(ctx, token, &listed,
		"list", "--repo", repo, "--state", "open", "--json", "--max-age", strconv.Itoa(pinaxMaxAge))
	if err != nil {
		return nil, err
	}
	invalid := errors.New("github: pinax list: the answer is not the expected JSON")
	if listed.Result == nil {
		return nil, invalid
	}
	accept := s.labels(repo).Accept
	numbers := map[int]bool{}
	for _, i := range listed.Result {
		if i.Number <= 0 || i.Labels == nil || i.BlockedBy == nil {
			return nil, invalid
		}
		ready := slices.ContainsFunc(i.Labels, func(l string) bool { return strings.EqualFold(l, accept) })
		if ready && !i.held() {
			numbers[i.Number] = true
		}
	}
	return numbers, nil
}

// bounded keeps the first max bytes and notes that there were more.
type bounded struct {
	b    bytes.Buffer
	max  int
	over bool
}

func (w *bounded) Write(p []byte) (int, error) {
	n := len(p)
	if room := w.max - w.b.Len(); len(p) > room {
		p, w.over = p[:room], true
	}
	w.b.Write(p)
	return n, nil
}

// run calls pinax with the token in the environment of the child, and nowhere
// else, and decodes its output into out. No error holds the token.
func (p *Pinax) run(ctx context.Context, token string, out any, args ...string) error {
	name := "github: pinax " + args[0]
	state, config := filepath.Join(p.Dir, "state"), filepath.Join(p.Dir, "config")
	for _, dir := range []string{state, config} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pinax", args...)
	cmd.Dir = p.Dir
	for _, key := range pinaxEnv {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	// pinax reads the two application data variables instead on Windows.
	cmd.Env = append(cmd.Env, "GH_TOKEN="+token,
		"XDG_STATE_HOME="+state, "XDG_CONFIG_HOME="+config, "LOCALAPPDATA="+state, "APPDATA="+config)
	stdout, stderr := &bounded{max: p.maxOutput}, &bounded{max: maxReason}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// A process the child leaves behind must not keep the call open.
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("%s: no answer within %s", name, p.Timeout)
	case err != nil:
		// Redact before the text is cut, so no part of the token stays.
		reason := strings.Join(strings.Fields(strings.ReplaceAll(stderr.b.String(), token, "***")), " ")
		if stderr.over {
			reason = "(stderr is too long to show)"
		}
		if runes := []rune(reason); len(runes) > maxRefusal {
			reason = string(runes[:maxRefusal]) + "…"
		}
		if reason != "" {
			return fmt.Errorf("%s: %w: %s", name, err, reason)
		}
		return fmt.Errorf("%s: %w", name, err)
	case stdout.over:
		return fmt.Errorf("%s: the answer is too large", name)
	}
	// The parse error can quote the output; leave it out.
	if json.Unmarshal(stdout.b.Bytes(), out) != nil {
		return fmt.Errorf("%s: the answer is not the expected JSON", name)
	}
	return nil
}
