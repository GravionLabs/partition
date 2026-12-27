package docs_test

import (
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
)

// fields names, per text, the code spans that are spelled like a refused key
// and are something else: a field of a message, a name in an answer or a
// reason.
var fields = map[string][]string{
	// The JSON of the read side.
	"read.md": {"repos", "workers", "daily_cost_limit", "accept_label", "skip_labels", "dependency_issues", "old_labels_ended",
		"refine_issues", "refine_label", "refine_limit", "red_base_revert", "red_base_revert_after",
		"refine_at", "refine_on_label", "refine_clears", "rhythms",
		"refine_proposals", "review_proposals_limit", "open_items_limit", "code_scanning", "secret_scanning", "sandbox", "item_user"},
	// The names of event types and of the reason of a message.
	"events.md":     {"code_scanning", "secret_scanning", "daily_cost_limit"},
	"github-app.md": {"code_scanning", "secret_scanning"},
	// The pull of a worker, a result shape and the reason a job waits.
	"protocol.md": {"repos", "proposals", "daily_cost_limit", "open_items_limit"},
	// The pull of a worker.
	"worker.md": {"repos"},
	// The names of a term in the protocol.
	"GLOSSARY.md": {"repos", "open_items_limit", "accept_label", "old_labels_ended", "rhythms", "observe_patterns", "sandbox", "item_user"},
	// The reason a job waits and the tool of the MCP server.
	// The name of a page of the pictures.
	"running.md": {"workers"},
	// The reason a job waits.
	"queue.md": {"daily_cost_limit", "open_items_limit"},
	// The sections of status and the code of a message.
	"watching.md": {"workers", "secret_scanning"},
	// The reason of a message and the key in the store.
	"configuration.md": {"secret_scanning", "observe_patterns", "sandbox"},
	// A shape of a result.
	"flow.md": {"proposals"},
	// A table of the database and the key of a setting in the store.
	"store.md": {"workers", "daily_cost_limit"},
	// The same reason and tool in the skill.
	"state.md": {"daily_cost_limit", "open_items_limit", "workers"},
	"SKILL.md": {"workers"},
	// The name of a tool of the MCP server.
	"mcp-tools.md": {"workers"},
}

// takeOver are the sections that tell how to get the refused keys out of a
// file, so they name them.
var takeOver = map[string]string{
	"configuration.md": "## Settings in the store",
	"updating.md":      "## Take the settings over into the store",
}

// refusedKeys are the keys partition.yaml is refused with: those the settings
// of the store replaced, and the keys below `repos`.
func refusedKeys() (all []string) {
	all = config.KeysOfTheStore()
	// base, user, test and release are words of their own, and
	// repositories.<owner/repo>.release is still a key of the file.
	for _, typ := range []reflect.Type{reflect.TypeFor[config.Repo](), reflect.TypeFor[config.ReleaseSpec]()} {
		for field := range typ.Fields() {
			key, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
			if key != "-" && !slices.Contains([]string{"repo", "base", "user", "test", "release", "faults"}, key) {
				all = append(all, key)
			}
		}
	}
	return all
}

var codeSpan = regexp.MustCompile("`([^`\n]+)`")

// testWithValue says whether key and what follows its colon set the refused
// `test` of a repository. Alone, `test` is a word of its own, so only the form
// with a value counts.
func testWithValue(key, rest string) bool {
	value, spaced := strings.CutPrefix(rest, " ")
	return spaced && strings.TrimSpace(value) != "" && (key == "test" || strings.HasSuffix(key, "release.test"))
}

// namedKeys returns the refused keys a text names: as a code span, alone, with
// a value or with a path, and at the start of a line of a YAML example.
func namedKeys(text string) []string {
	var found []string
	keys := refusedKeys()
	for _, span := range codeSpan.FindAllStringSubmatch(text, -1) {
		name, rest, _ := strings.Cut(span[1], ":")
		if testWithValue(name, rest) {
			found = append(found, "test")
		}
		for _, key := range keys {
			below := strings.HasPrefix(name, key+".") || strings.HasPrefix(name, key+"[") ||
				strings.HasPrefix(name, "release."+key)
			if name == key || below {
				found = append(found, key)
			}
		}
	}
	yaml := false
	for line := range strings.Lines(text) {
		if fence, is := strings.CutPrefix(strings.TrimSpace(line), "```"); is {
			yaml = fence == "yaml"
			continue
		}
		// repositories.<owner/repo> is a key of the file; a key of a repository
		// shows at any depth.
		name, rest, has := strings.Cut(strings.TrimLeft(line, " -{"), ":")
		if yaml && testWithValue(name, rest) {
			found = append(found, "test")
		}
		top := !strings.HasPrefix(line, " ")
		if yaml && has && slices.Contains(keys, name) && (top || !slices.Contains(config.KeysOfTheStore(), name)) {
			found = append(found, name)
		}
	}
	return found
}

func TestPublishedTextsNameNoKeyTheFileRefuses(t *testing.T) {
	t.Parallel()
	pages := publishedPages(t)
	paths := []string{"../README.md"}
	for _, page := range pages {
		paths = append(paths, page)
	}
	paths = append(paths, ownPages(t, pages)...)
	paths = append(paths, filesBelow(t, "../skills")...)
	for _, path := range paths {
		name := filepath.Base(path)
		text := read(t, path)
		if heading, ok := takeOver[name]; ok {
			before, after, found := strings.Cut(text, "\n"+heading+"\n")
			if !found {
				t.Fatalf("%s has no section %q", path, heading)
			}
			_, after, _ = strings.Cut(after, "\n## ")
			text = before + "\n## " + after
		}
		for _, key := range namedKeys(text) {
			if !slices.Contains(fields[name], key) {
				t.Errorf("%s names the key %q, which partition.yaml refuses", path, key)
			}
		}
	}
}

func TestNamedKeys(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{
		"a repository that is not in `repos`",
		"with `proposals: true`",
		"`close_issues` is on",
		"`github.accept_label`",
		"`release.test_needs`",
		"`repos[].base`",
		"```yaml\nrepos:\n```",
		"```yaml\n    plan_issues: true\n```",
		"With `test: true` a candidate is tried",
		"`release.test: false`",
		"```yaml\n      test: false\n```",
	} {
		if len(namedKeys(bad)) == 0 {
			t.Errorf("%q passes", bad)
		}
	}
	for _, fine := range []string{
		"`--close-issues` is on",
		"`--test=false` and a `test` timer",
		"a `release` section, `repositories.<owner/repo>.release.faults`",
		"`worker.yaml` with `repositories`",
		"```yaml\nrepositories:\n  acme/shop: {}\n```",
		"```text\nrepos: x\n```",
	} {
		if found := namedKeys(fine); len(found) != 0 {
			t.Errorf("%q is refused: %v", fine, found)
		}
	}
}

func TestTheSecondMachineHasOneName(t *testing.T) {
	t.Parallel()
	mac := regexp.MustCompile(`["/` + "`" + `]mac["/` + "`" + `]`)
	paths := []string{"../AGENTS.md", "../README.md"}
	for _, page := range publishedPages(t) {
		paths = append(paths, page)
	}
	paths = append(paths, filesBelow(t, "../site/src/content/docs")...)
	paths = append(paths, filesBelow(t, "../skills")...)
	for _, path := range paths {
		if found := mac.FindString(read(t, path)); found != "" {
			t.Errorf("%s calls the second machine mac, not laptop: %s", path, found)
		}
	}
}
