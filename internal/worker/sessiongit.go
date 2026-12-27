package worker

// A session runs git itself, in the clone it shares with earlier sessions. It
// starts with the settings the worker uses for its own commands (guard.go) in
// its environment, extended to the events and the programs only a session
// reaches. A session can switch them off again for itself.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// sessionEvents are the events of git that a command of a session can fire.
var sessionEvents = []string{
	"applypatch-msg", "pre-applypatch", "post-applypatch", "pre-commit", "pre-merge-commit",
	"prepare-commit-msg", "commit-msg", "post-commit", "pre-rebase", "post-checkout", "post-merge",
	"pre-push", "pre-receive", "update", "proc-receive", "post-receive", "post-update",
	"reference-transaction", "push-to-checkout", "pre-auto-gc", "post-rewrite",
	"sendemail-validate", "fsmonitor-watchman", "post-index-change",
}

// externalDiff stands for a diff program of the clone, so that git diff still
// shows a difference.
const externalDiff = `f() { git diff --no-index --no-ext-diff -- "$2" "$5"; :; }; f`

// fallback is what stands for a program the clone names under the key of s when
// the person has none. Keys the guard of the worker handles are not among them.
func fallback(s setting) (string, bool) {
	section, sub, name := s.split()
	switch section {
	case "alias":
		return "!false", true
	case "core":
		switch name {
		case "editor":
			return "false", true
		case "pager":
			return "cat", true
		}
	case "sequence":
		return "false", name == "editor"
	case "pager":
		// A boolean names no program.
		return "false", !isBool(s.value)
	case "diff":
		switch name {
		case "external", "command":
			return externalDiff, true
		case "textconv":
			return "cat", true
		}
	case "interactive":
		return "cat", name == "difffilter"
	case "gpg":
		if name == "defaultkeycommand" {
			return "false", true
		}
		program := map[string]string{"": "gpg", "openpgp": "gpg", "x509": "gpgsm", "ssh": "ssh-keygen"}[sub]
		if program == "" {
			program = "false"
		}
		return program, name == "program"
	case "trailer":
		return "true", name == "command" || name == "cmd"
	case "difftool", "mergetool", "browser", "man":
		return "false", name == "cmd" || name == "path"
	case "tar":
		return "false", name == "command"
	case "submodule":
		return "checkout", name == "update" && strings.HasPrefix(s.value, "!")
	case "instaweb":
		return "false", name == "httpd"
	case "imap":
		return "false", name == "tunnel"
	case "sendemail":
		// An absolute path as smtpServer is a program, another value a host.
		if name == "smtpserver" {
			return os.DevNull, filepath.IsAbs(s.value)
		}
		return "false", strings.HasSuffix(name, "cmd")
	case "lfs":
		// git lfs runs these from a hook or filter of the person.
		switch {
		case strings.HasPrefix(sub, "customtransfer."):
			return "false", name == "path"
		case strings.HasPrefix(sub, "extension."):
			return "cat", name == "clean" || name == "smudge"
		}
	}
	return "", false
}

// sessionGit returns the variables a session in the worktree w gets beside
// environ, and the names of the hooks of the clone they switch off. temp holds
// the file that stands for the system config.
func (r *repositories) sessionGit(ctx context.Context, w *worktree, temp string, environ []string) (env, off []string, err error) {
	values := map[string]string{}
	for _, entry := range environ {
		name, value, _ := strings.Cut(entry, "=")
		values[name] = value
	}
	lookup := func(name string) (string, bool) { v, ok := values[name]; return v, ok }

	// Read as the session reads it, so that nothing held back from it shows.
	out, err := toolWith(ctx, r.timeout, w.Path, environ, r.git, listSettings...)
	if err != nil {
		return nil, nil, because("The config of the clone could not be read.", err)
	}
	all, err := r.included(ctx, w.Path, environ, values["HOME"], parseSettings(out))
	if err != nil {
		return nil, nil, because("A file the config of the clone includes could not be read.", err)
	}

	mine, first := map[string]string{}, map[string]string{}
	for _, s := range all {
		if !s.clone {
			if _, ok := first[s.key]; !ok {
				first[s.key] = s.value
			}
			mine[s.key] = s.value
		}
	}
	var more [][2]string
	remotes := []string{"origin"}
	for _, s := range all {
		if !s.clone {
			continue
		}
		// Git adds up its values, so no later one takes it back.
		if s.key == "gc.recentobjectshook" {
			return nil, nil, because("The clone sets gc.recentObjectsHook, which cannot be switched off for a session.",
				errors.New("remove it from the config of the clone"))
		}
		section, sub, name := s.split()
		if section == "remote" && (name == "uploadpack" || name == "receivepack") && !slices.Contains(remotes, sub) {
			remotes = append(remotes, sub)
		}
		if value, ok := fallback(s); ok {
			if own, ok := mine[s.key]; ok {
				value = own
			}
			more = append(more, [2]string{s.key, value})
		}
	}
	g := guardFor(all, lookup, sessionEvents, more...)

	// Git takes the first uploadpack and receivepack of a remote, so these go
	// before the clone: in the system config, which it reads first.
	system := filepath.Join(temp, "gitconfig")
	set := func(key, value string) error {
		_, err := toolWith(ctx, r.timeout, temp, environ, r.git, "config", "--file", system, "--add", key, value)
		return err
	}
	if none := values["GIT_CONFIG_NOSYSTEM"]; none == "" || none == "0" || strings.EqualFold(none, "false") {
		path, ok := values["GIT_CONFIG_SYSTEM"]
		if !ok {
			// Git before 2.42 does not name it.
			if path, err = toolWith(ctx, r.timeout, temp, environ, r.git, "var", "GIT_CONFIG_SYSTEM"); err != nil {
				path = "/etc/gitconfig"
			}
		}
		if err := set("include.path", path); err != nil {
			return nil, nil, err
		}
	}
	// A push into a repository on this machine drops the settings of the
	// environment for its receive-pack, and keeps this file.
	if err := set("core.hooksPath", g.hooksPath); err != nil {
		return nil, nil, err
	}
	for _, remote := range remotes {
		for name, program := range map[string]string{"uploadpack": "git-upload-pack", "receivepack": "git-receive-pack"} {
			key := "remote." + remote + "." + name
			if own, ok := first[key]; ok {
				program = own
			}
			if err := set(key, program); err != nil {
				return nil, nil, err
			}
		}
	}
	g.env = append(g.env, "GIT_CONFIG_SYSTEM="+system, "GIT_CONFIG_NOSYSTEM=0")

	off, err = r.switchedOff(ctx, w, values["HOME"], all)
	if err != nil {
		// The hooks are off all the same; only their names are missing.
		r.logger(ctx).Warn("hooks of the clone not listed", "clone", w.Clone, "error", err)
	}
	return g.env, off, nil
}

// included adds the entries of every file the config of the clone includes,
// also under a condition that does not hold now: the session can make it hold.
func (r *repositories) included(ctx context.Context, dir string, environ []string, home string, all []setting) ([]setting, error) {
	read := map[string]bool{}
	for i := 0; i < len(all); i++ {
		s := all[i]
		if section, _, name := s.split(); !s.clone || name != "path" || section != "include" && section != "includeif" {
			continue
		}
		path := expandHome(s.value, home)
		if !filepath.IsAbs(path) {
			from := strings.TrimPrefix(s.origin, "file:")
			if !filepath.IsAbs(from) {
				from = filepath.Join(dir, from)
			}
			path = filepath.Join(filepath.Dir(from), path)
		}
		if read[path] {
			continue
		}
		read[path] = true
		// Git passes over a file that is not there.
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		out, err := toolWith(ctx, r.timeout, dir, environ, r.git, append(slices.Clone(listSettings), "--file", path)...)
		if err != nil {
			return nil, err
		}
		for _, entry := range parseSettings(out) {
			entry.clone = true
			all = append(all, entry)
		}
	}
	return all, nil
}

func expandHome(path, home string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return path
}

// switchedOff names the hooks of the clone that a session does not run: those
// of its hooks directory and of its core.hooksPath, and those of its config.
func (r *repositories) switchedOff(ctx context.Context, w *worktree, home string, all []setting) ([]string, error) {
	common, _, err := r.commonDir(ctx, w.Clone)
	if err != nil {
		return nil, errors.New("git did not name its directory")
	}
	dirs := []string{filepath.Join(common, "hooks")}
	var names []string
	for _, s := range all {
		if !s.clone {
			continue
		}
		section, sub, name := s.split()
		switch {
		case s.key == "core.hookspath":
			path := expandHome(s.value, home)
			if !filepath.IsAbs(path) {
				path = filepath.Join(w.Path, path)
			}
			dirs = append(dirs, path)
		case section == "hook" && (name == "command" || name == "event"):
			names = append(names, "hook."+sub)
		}
	}
	for _, dir := range dirs {
		// Only the names git runs: the directory can be any of the machine.
		for _, event := range sessionEvents {
			// What cannot be looked at, git does not run either.
			if info, err := os.Stat(filepath.Join(dir, event)); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
				names = append(names, event)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}
