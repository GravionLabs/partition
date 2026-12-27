package worker

// The worktrees of a repository share one clone, and a session can write its
// hooks directory and its config. Every git command of the worker runs with
// the settings of the person (system, global and environment) over those of the
// clone that name a program. What a fixed setting can switch off holds also
// against a session that writes meanwhile; a filter and a hook of the config
// have to be read from the clone first.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// setting is one entry of the configuration git sees in a directory.
type setting struct {
	// clone is set for an entry of the config of the clone or of a worktree,
	// also through an include.
	clone      bool
	key, value string
	// origin says where the entry is from, as file:<path>.
	origin string
}

// split divides a key into section, subsection and name.
func (s setting) split() (section, sub, name string) {
	section, rest, _ := strings.Cut(s.key, ".")
	if i := strings.LastIndex(rest, "."); i >= 0 {
		return section, rest[:i], rest[i+1:]
	}
	return section, "", rest
}

// settingsOf reads the configuration of dir. Reading executes nothing.
func (r *repositories) settingsOf(ctx context.Context, dir string) ([]setting, error) {
	out, err := tool(ctx, r.timeout, dir, r.git, listSettings...)
	if err != nil {
		return nil, err
	}
	return parseSettings(out), nil
}

var listSettings = []string{"config", "--list", "--show-scope", "--show-origin", "--includes", "-z"}

func parseSettings(out string) []setting {
	var all []setting
	fields := strings.Split(out, "\x00")
	for i := 0; i+2 < len(fields); i += 3 {
		key, value, ok := strings.Cut(fields[i+2], "\n")
		if !ok {
			// A key without a value is a true boolean.
			value = "true"
		}
		all = append(all, setting{clone: fields[i] == "local" || fields[i] == "worktree", key: key, value: value, origin: fields[i+1]})
	}
	return all
}

// guard is what one git command of the worker runs with.
type guard struct {
	env []string
	// uploadPack is the command of the person for a fetch.
	uploadPack string
	// hooksPath is where git takes the hooks of the person from.
	hooksPath string
	// group is set when the clone makes a group of remotes named origin.
	group bool
	// hooks are the events the person has a hook for.
	hooks map[string]bool
}

func (r *repositories) guard(ctx context.Context, dir string) (guard, error) {
	all, err := r.settingsOf(ctx, dir)
	if err != nil {
		return guard{}, err
	}
	return newGuard(all, os.LookupEnv), nil
}

// guarded runs git in dir under g.
func (r *repositories) guarded(ctx context.Context, dir string, g guard, args ...string) (string, error) {
	if args[0] == "fetch" {
		// Git would fetch the members of the group, each with its own programs.
		if g.group {
			return "", errors.New("the clone makes a group of remotes named origin, which the worker does not fetch")
		}
		// An option, as the first value of the key counts, not the last.
		args = append([]string{"fetch", "--upload-pack=" + g.uploadPack, "--no-recurse-submodules"}, args[1:]...)
	}
	return toolEnv(ctx, r.timeout, dir, g.env, r.git, args...)
}

// hookEvents are the events the git commands of the worker can fire.
var hookEvents = []string{"post-checkout", "reference-transaction", "post-index-change", "pre-auto-gc"}

func newGuard(all []setting, lookup func(string) (string, bool)) guard {
	return guardFor(all, lookup, hookEvents)
}

// guardFor is newGuard for commands that can fire events, with more entries of
// the config after its own.
func guardFor(all []setting, lookup func(string) (string, bool), events []string, more ...[2]string) guard {
	// mine are the last values of the person, first their first ones, and
	// named the keys the clone sets.
	mine, first, named := map[string]string{}, map[string]string{}, map[string]bool{}
	for _, s := range all {
		if s.clone {
			named[s.key] = true
			continue
		}
		if _, ok := first[s.key]; !ok {
			first[s.key] = s.value
		}
		mine[s.key] = s.value
	}
	env := func(name string) string { v, _ := lookup(name); return v }

	var config [][2]string
	set := func(key, value string) { config = append(config, [2]string{key, value}) }

	// A relative path of the person would lead into a worktree, which the
	// session writes.
	hooksPath := os.DevNull
	if v := mine["core.hookspath"]; filepath.IsAbs(v) || strings.HasPrefix(v, "~") {
		hooksPath = v
	}
	set("core.hooksPath", hooksPath)
	fsmonitor := "false"
	if v := mine["core.fsmonitor"]; isBool(v) || filepath.IsAbs(v) || strings.HasPrefix(v, "~") {
		fsmonitor = v
	}
	set("core.fsmonitor", fsmonitor)
	set("protocol.ext.allow", "never")

	// The empty value drops every helper read before, also those for a URL.
	set("credential.helper", "")
	for _, s := range all {
		if section, _, name := s.split(); !s.clone && section == "credential" && name == "helper" {
			set(s.key, s.value)
		}
	}

	// Hooks the config defines. An event the person has no hook for is
	// switched off as a whole.
	g := guard{hooks: map[string]bool{}, hooksPath: hooksPath, uploadPack: "git-upload-pack"}
	dir := hooksPath
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		dir = filepath.Join(env("HOME"), rest)
	}
	for _, s := range all {
		if section, sub, name := s.split(); !s.clone && section == "hook" && name == "event" && mine["hook."+sub+".command"] != "" {
			g.hooks[s.value] = true
		}
	}
	for _, event := range events {
		if info, err := os.Stat(filepath.Join(dir, event)); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			g.hooks[event] = true
		}
		if !g.hooks[event] {
			set("hook."+event+".enabled", "false")
		}
	}

	done := map[string]bool{}
	for _, s := range all {
		if !s.clone {
			continue
		}
		section, sub, name := s.split()
		// An empty name is a name to git too.
		switch {
		case section == "filter" && !done["filter."+sub]:
			done["filter."+sub] = true
			// An empty command leaves the files as they are stored. A key
			// nobody set stays unset: git ignores smudge and clean beside a
			// process, also an empty one.
			required := mine["filter."+sub+".required"]
			for _, name := range []string{"smudge", "clean", "process"} {
				key := "filter." + sub + "." + name
				command, ok := mine[key]
				if ok || named[key] {
					set(key, command)
				}
				if name == "process" && !ok && named[key] {
					// It takes the smudge and clean of the person with it.
					required = "false"
				}
			}
			if required == "" {
				required = "false"
			}
			set("filter."+sub+".required", required)
		case section == "merge" && name == "driver" && !done["merge."+sub]:
			done["merge."+sub] = true
			// A merge of the worker, to see what conflicted, would run it.
			command, ok := mine["merge."+sub+".driver"]
			if !ok {
				command = "false"
			}
			set("merge."+sub+".driver", command)
		case section == "hook" && (name == "command" || name == "event") && !done["hook."+sub]:
			done["hook."+sub] = true
			if command, ok := mine["hook."+sub+".command"]; ok {
				set("hook."+sub+".command", command)
			} else {
				set("hook."+sub+".enabled", "false")
			}
		}
	}
	if named["core.alternaterefscommand"] {
		command, ok := mine["core.alternaterefscommand"]
		if !ok {
			command = "false"
		}
		set("core.alternateRefsCommand", command)
	}
	// Its values add up, so the maintenance that would run it is left out.
	if named["gc.recentobjectshook"] {
		set("maintenance.auto", "false")
		set("gc.auto", "0")
	}

	// Git takes a transport it does not know for a program git-remote-<name>,
	// and without one for an alias, which the clone can name. Only the
	// transports of this list are tried, and the alias of each is fixed: file,
	// git and ssh have no such program either.
	allowed := transports(mine, lookup)
	for _, transport := range allowed {
		key := "alias.remote-" + transport
		command, ok := mine[key]
		if !ok {
			command = "!false"
		}
		set(key, command)
	}

	// The variables go over the config, whenever it is written.
	variable := func(name, value string) { g.env = append(g.env, name+"="+value) }
	variable("GIT_ALLOW_PROTOCOL", strings.Join(allowed, ":"))
	if _, ok := lookup("GIT_SSH_COMMAND"); !ok {
		command, ok := mine["core.sshcommand"]
		if !ok {
			command = "ssh"
			if program := env("GIT_SSH"); program != "" {
				command = "'" + strings.ReplaceAll(program, "'", `'\''`) + "'"
			}
		}
		variable("GIT_SSH_COMMAND", command)
	}
	if _, ok := lookup("GIT_ASKPASS"); !ok {
		command, ok := mine["core.askpass"]
		if !ok {
			command = env("SSH_ASKPASS")
		}
		variable("GIT_ASKPASS", command)
	}
	if _, ok := lookup("GIT_PROXY_COMMAND"); !ok {
		command := mine["core.gitproxy"]
		if strings.Contains(command, " for ") {
			command = ""
		}
		variable("GIT_PROXY_COMMAND", command)
	}
	if v, ok := first["remote.origin.uploadpack"]; ok {
		g.uploadPack = v
	}
	for key := range named {
		if section, _, name := (setting{key: key}).split(); section == "remote" && name == "uploadpack" {
			// A lazy fetch of a partial clone takes the command from the config.
			variable("GIT_NO_LAZY_FETCH", "1")
			break
		}
	}
	g.group = named["remotes.origin"]

	// After the entries of the environment of the worker, so these count.
	n, err := strconv.Atoi(env("GIT_CONFIG_COUNT"))
	if err != nil || n < 0 {
		n = 0
	}
	for _, entry := range append(config, more...) {
		variable("GIT_CONFIG_KEY_"+strconv.Itoa(n), entry[0])
		variable("GIT_CONFIG_VALUE_"+strconv.Itoa(n), entry[1])
		n++
	}
	variable("GIT_CONFIG_COUNT", strconv.Itoa(n))
	return g
}

// transports are those a command of the worker may use, never ext: those of
// GIT_ALLOW_PROTOCOL when the environment sets it, else the ones of git and
// those the config of the person allows, without those it forbids. mine are
// the values of the person.
func transports(mine map[string]string, lookup func(string) (string, bool)) []string {
	var names []string
	if list, ok := lookup("GIT_ALLOW_PROTOCOL"); ok {
		names = strings.Split(list, ":")
	} else {
		// The variable goes over protocol.allow, so that is read here.
		if mine["protocol.allow"] != "never" {
			names = []string{"file", "git", "http", "https", "ssh"}
		}
		for key, value := range mine {
			section, name, key := (setting{key: key}).split()
			if section != "protocol" || name == "" || key != "allow" {
				continue
			}
			names = slices.DeleteFunc(names, func(p string) bool { return p == name })
			if value != "never" {
				names = append(names, name)
			}
		}
		slices.Sort(names)
	}
	return slices.DeleteFunc(names, func(p string) bool { return p == "ext" || p == "" })
}

func isBool(v string) bool {
	switch strings.ToLower(v) {
	case "true", "false", "yes", "no", "on", "off", "1", "0":
		return true
	}
	return false
}
