package worker

// A session shares the clone with the jobs after it. The worker executes
// nothing of what it plants there, but names it: a later session does.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// watched is the state of a clone: a fingerprint by hook or key.
type watched struct {
	hooks, config map[string]string
}

// watch takes the state of clone and returns the function that logs, once,
// what differs from it then. Only names are logged, never a value.
func (r *repositories) watch(ctx context.Context, clone string, log *slog.Logger) func() {
	// The job may be stopped by the time it ends.
	ctx = context.WithoutCancel(ctx)
	before := r.state(ctx, clone, log)
	return func() {
		after := r.state(ctx, clone, log)
		var changed []string
		changed = append(changed, differing("hook ", before.hooks, after.hooks)...)
		changed = append(changed, differing("", before.config, after.config)...)
		if len(changed) > 0 {
			log.Warn("the clone changed during the job: a later session runs what it names",
				"clone", clone, "changed", strings.Join(changed, ", "))
		}
	}
}

// differing names what differs. A state that could not be read is nil and
// differs from nothing.
func differing(prefix string, before, after map[string]string) []string {
	if before == nil || after == nil {
		return nil
	}
	found := map[string]bool{}
	for name, value := range before {
		if now, ok := after[name]; !ok || now != value {
			found[prefix+name] = true
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			found[prefix+name] = true
		}
	}
	return slices.Sorted(maps.Keys(found))
}

func (r *repositories) state(ctx context.Context, clone string, log *slog.Logger) watched {
	var s watched
	var err error
	if s.hooks, err = r.hookFiles(ctx, clone); err != nil {
		log.Warn("hooks directory of the clone not read", "clone", clone, "error", err)
	}
	all, err := r.settingsOf(ctx, clone)
	if err != nil {
		// The output of git about a broken file may quote it.
		log.Warn("config of the clone not read", "clone", clone)
		return s
	}
	s.config = map[string]string{}
	for _, entry := range all {
		if entry.clone && runsProgram(entry) {
			s.config[keyName(entry)] += fmt.Sprintf("%q", entry.value)
		}
	}
	return s
}

// hookFiles returns mode and content of every hook of the clone. The samples
// of git are none.
func (r *repositories) hookFiles(ctx context.Context, clone string) (map[string]string, error) {
	common, _, err := r.commonDir(ctx, clone)
	if err != nil {
		// The output of git about a broken config may quote it.
		return nil, errors.New("git did not name it")
	}
	dir := filepath.Join(common, "hooks")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	found := map[string]string{}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sample") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		// A link counts with what it leads to. Only a file is opened: a pipe
		// would not end.
		print, err := os.Readlink(path)
		if err != nil {
			print = ""
		}
		if info, err := os.Stat(path); err == nil {
			print += " " + info.Mode().String()
			if info.Mode().IsRegular() {
				sum, err := hashFile(path)
				if err != nil {
					return nil, err
				}
				print += fmt.Sprintf(" %d %s", info.Size(), sum)
			}
		}
		found[e.Name()] = print
	}
	return found, nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	// A hook is small; reading more would only hold the job up, and the size
	// is compared too.
	if _, err := io.Copy(h, io.LimitReader(f, maxResultBytes)); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// runsProgram reports whether an entry names a program git can execute, or
// leads to one.
func runsProgram(s setting) bool {
	section, sub, name := s.split()
	switch section {
	case "alias":
		return true
	case "core":
		return slices.Contains([]string{"hookspath", "fsmonitor", "sshcommand", "askpass", "gitproxy", "alternaterefscommand"}, name)
	case "credential":
		return name == "helper"
	case "remote":
		return name == "uploadpack" || name == "receivepack" || name == "vcs" ||
			(name == "url" || name == "pushurl") && strings.Contains(s.value, "::")
	case "remotes":
		return name == "origin"
	case "url":
		return strings.Contains(sub, "::")
	case "protocol":
		return name == "allow"
	case "filter":
		return name == "smudge" || name == "clean" || name == "process"
	case "hook":
		return name == "command" || name == "event"
	case "merge":
		return name == "driver"
	case "gc":
		return name == "recentobjectshook"
	case "include", "includeif":
		return name == "path"
	}
	return false
}

// keyName is the key of an entry without what a subsection can hold of a
// value: a URL of a rewrite, a condition, the login in a URL.
func keyName(s setting) string {
	section, sub, name := s.split()
	switch {
	case sub == "":
		return s.key
	case section == "url" || section == "includeif":
		sub = "*"
	case section == "credential" && strings.ContainsAny(sub, "@?#"):
		u, err := url.Parse(sub)
		if err != nil || u.Host == "" {
			sub = "*"
			break
		}
		u.User, u.RawQuery, u.Fragment = nil, "", ""
		sub = u.String()
	}
	return section + "." + sub + "." + name
}
