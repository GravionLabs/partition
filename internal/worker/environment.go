package worker

// The variables a session takes over from the environment of the worker
// (docs/worker.md). The git and gh calls of the worker itself keep the whole
// environment (exec.go). For a job with a token, both lose the logins in it
// (sessiontoken.go).

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/restart"
	"go.yaml.in/yaml/v3"
)

// inheritAll is the value of inherit that hands a session every variable.
const inheritAll = "all"

// defaultInherit are the variables every session takes over, with each one
// whose name starts with localePrefix. No name that looks like a secret is
// among them.
var defaultInherit = []string{
	// Programs, home and temporary directories, certificates and proxies.
	"PATH", "HOME", "USERPROFILE", "SystemRoot", "TMPDIR", "TMP", "TEMP",
	"SSL_CERT_FILE", "SSL_CERT_DIR",
	"ALL_PROXY", "all_proxy", "HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy",
	// The user, the shell, the terminal and the locale.
	"USER", "LOGNAME", "SHELL", "TERM", "TZ", "LANG",
	// The XDG base directories.
	"XDG_CACHE_HOME", "XDG_CONFIG_DIRS", "XDG_CONFIG_HOME", "XDG_DATA_DIRS", "XDG_DATA_HOME",
	"XDG_RUNTIME_DIR", "XDG_STATE_HOME",
	// The logins of git, gh and claude: where they are, not what they are.
	// gh reads the key ring over the session bus on Linux.
	"DBUS_SESSION_BUS_ADDRESS", "SSH_AUTH_SOCK", "GH_HOST", "GH_CONFIG_DIR", "CLAUDE_CONFIG_DIR",
}

const localePrefix = "LC_"

// secretWords are the parts of a name that say the variable holds a secret.
var secretWords = []string{"TOKEN", "KEY", "SECRET", "PASSWORD"}

func looksSecret(name string) bool {
	name = strings.ToUpper(name)
	return slices.ContainsFunc(secretWords, func(word string) bool { return strings.Contains(name, word) })
}

// neverInherited are no session's business: the database of the dispatcher,
// and the service of the worker, which a process it starts is not.
var neverInherited = []string{"PARTITION_DATABASE_URL", restart.EnvService}

// setForSession are set by the worker for each session.
var setForSession = []string{"PARTITION_RESULT", "AGENT_EVENTS_DIR", "PARTITION_TIER", markVariable}

// loginVariables hold a login of gh or of claude.
var loginVariables = []string{"GH_TOKEN", "GITHUB_TOKEN", "ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN"}

// Inherit is inherit of worker.yaml: names that are added to the default, or
// all.
type Inherit struct {
	All   bool
	Names []string
}

var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var errInherit = errors.New("inherit must be a list of variable names or all")

// UnmarshalYAML reads a list of names or the word all.
func (i *Inherit) UnmarshalYAML(node *yaml.Node) error {
	switch {
	case node.Kind == yaml.ScalarNode && node.Value == inheritAll:
		i.All = true
		return nil
	case node.Kind == yaml.SequenceNode:
		if err := node.Decode(&i.Names); err != nil {
			return fmt.Errorf("%w: %w", errInherit, err)
		}
		return nil
	}
	return fmt.Errorf("line %d: %w", node.Line, errInherit)
}

func (i Inherit) check() error {
	for _, name := range i.Names {
		// The text is not repeated: who writes NAME=value there gave a secret.
		if !variableName.MatchString(name) {
			return fmt.Errorf("%w: an entry is no name of a variable", errInherit)
		}
		if slices.Contains(neverInherited, name) {
			return fmt.Errorf("inherit may not name %s: no session gets it", name)
		}
	}
	return nil
}

func (i Inherit) takes(name string) bool {
	switch {
	case slices.Contains(neverInherited, name):
		return false
	case i.All:
		return true
	case slices.Contains(defaultInherit, name), slices.Contains(i.Names, name):
		return true
	}
	return strings.HasPrefix(name, localePrefix) && !looksSecret(name)
}

// split parts environ, entries NAME=value, into the entries a session takes
// over and the sorted names of those it does not. An entry without a name is
// in neither: nothing of it can be named without showing a value.
func (i Inherit) split(environ []string) (taken, held []string) {
	for _, entry := range environ {
		name, _, ok := strings.Cut(entry, "=")
		switch {
		case !ok || name == "" || slices.Contains(setForSession, name):
		case i.takes(name):
			taken = append(taken, entry)
		default:
			held = append(held, name)
		}
	}
	slices.Sort(held)
	return taken, slices.Compact(held)
}

// toolless are the variables a session without tools takes over: those of every
// session without the logins of GitHub and git, and without the switches of
// Claude Code, which are settings of the machine. The login of the harness and
// the choice of its provider stay.
func (i Inherit) toolless(environ []string) []string {
	taken, _ := i.split(environ)
	return slices.DeleteFunc(taken, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		upper := strings.ToUpper(name)
		switch {
		case strings.HasPrefix(upper, "CLAUDE_CODE_"):
			return !slices.Contains(keptSwitches, upper)
		case strings.HasPrefix(upper, "GH_"), strings.HasPrefix(upper, "GITHUB_"):
			return true
		}
		return upper == "SSH_AUTH_SOCK"
	})
}

// keptSwitches are the CLAUDE_CODE_ variables that say how the harness logs in.
var keptSwitches = []string{"CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"}

// environment is the whole environment of the session of a coding agent. It
// stands here, beside what decides which variables a session gets, as this file
// is a protected path (ADR 0009).
func (h harnessRun) environment() []string {
	env, _ := h.inherit.split(os.Environ())
	env = append(env, "PARTITION_RESULT="+h.resultFile, "AGENT_EVENTS_DIR="+h.eventsDir, "PARTITION_TIER="+h.session.Tier)
	// The last value of a name counts, so these go over the inherited ones.
	env = append(env, h.git...)
	if h.mark != "" {
		marks := append(marksIn(os.Environ()), h.mark)
		env = append(env, markVariable+"="+strings.Join(marks, ","))
	}
	// Last: it goes over the inherited logins and the git settings above.
	return h.token.apply(env)
}

// HeldBack are the variables of the environment of the worker that no session
// gets. It holds names only.
type HeldBack struct {
	Names []string
	// Logins are those of Names that hold a login of gh or of claude.
	Logins []string
}

// LoginHint says what a session needs when a login variable is held back.
const LoginHint = "a session then needs a login stored on this machine, or the name in inherit of worker.yaml"

// HeldBack says what of the environment of this process no session gets.
func (c Config) HeldBack() HeldBack {
	_, names := c.Inherit.split(os.Environ())
	held := HeldBack{Names: names}
	for _, name := range names {
		if slices.Contains(loginVariables, name) {
			held.Logins = append(held.Logins, name)
		}
	}
	return held
}

// logInherited says at the start what the sessions get and do not get.
func (w *Worker) logInherited() {
	if w.config.Inherit.All {
		w.log.Warn("inherit is all: every session gets the environment of the worker, with each token and key in it")
	}
	held := w.config.HeldBack()
	if len(held.Names) > 0 {
		w.log.Info("variables held back from sessions", "names", strings.Join(held.Names, ", "))
	}
	if len(held.Logins) > 0 {
		w.log.Warn("a login variable is held back: "+LoginHint, "names", strings.Join(held.Logins, ", "))
	}
}
