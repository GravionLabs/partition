package docs_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/GravionLabs/partition/internal/mcp"
	"github.com/GravionLabs/partition/internal/signin"
)

const skillFolder = "../skills/partition"

var (
	markdownLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	heading      = regexp.MustCompile("(?m)^#{1,6} (.+)$")
	codeName     = regexp.MustCompile("`([a-z_]+)`")
)

// anchor returns the anchor GitHub gives a heading.
func anchor(title string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
			out.WriteRune(r)
		case r == ' ':
			out.WriteByte('-')
		}
	}
	return out.String()
}

func TestAnchor(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"The way back":                 "the-way-back",
		"`no route to host` on laptop": "no-route-to-host-on-laptop",
		"5. Start the dispatcher":      "5-start-the-dispatcher",
	} {
		if got := anchor(title); got != want {
			t.Errorf("anchor(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestEveryLinkOfTheSkillHasItsTarget(t *testing.T) {
	t.Parallel()
	intoDocs := 0
	for _, file := range filesBelow(t, skillFolder) {
		for _, m := range markdownLink.FindAllStringSubmatch(read(t, file), -1) {
			path, fragment, _ := strings.Cut(m[1], "#")
			target := file
			if path != "" {
				target = filepath.Join(filepath.Dir(file), path)
			}
			if _, err := os.Stat(target); err != nil {
				t.Errorf("%s links to %s, which is not there", file, m[1])
				continue
			}
			if strings.HasPrefix(filepath.ToSlash(target), "../docs/") {
				intoDocs++
			}
			if fragment == "" {
				continue
			}
			var anchors []string
			for _, h := range heading.FindAllStringSubmatch(read(t, target), -1) {
				anchors = append(anchors, anchor(h[1]))
			}
			if !slices.Contains(anchors, fragment) {
				t.Errorf("%s links to %s, a heading that is not there", file, m[1])
			}
		}
	}
	if intoDocs == 0 {
		t.Error("no link into docs/ found")
	}
}

func TestTheSkillNamesWhatNeedsAYes(t *testing.T) {
	t.Parallel()
	_, list, found := strings.Cut(read(t, skillFolder+"/SKILL.md"), "\n## Only after a yes\n")
	if !found {
		t.Fatal("SKILL.md does not say what needs a yes")
	}
	list, _, _ = strings.Cut(list, "\n## ")
	for _, step := range []string{"stop", "restart", "update", "unpause", "giving back", "adding a repository"} {
		if !strings.Contains(list, "**"+step+"**") {
			t.Errorf("SKILL.md does not name %q among the steps that need a yes", step)
		}
	}
	for _, file := range filesBelow(t, skillFolder+"/references") {
		if !strings.Contains(read(t, file), "\n## Only after a yes\n") {
			t.Errorf("%s does not say what needs a yes", file)
		}
	}
}

// toolsOf returns the names of the tools an MCP server offers.
func toolsOf(t *testing.T, server *mcp.Server) []string {
	t.Helper()
	var out bytes.Buffer
	list := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	if err := server.Serve(t.Context(), list, &out); err != nil {
		t.Fatal(err)
	}
	var message struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &message); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range message.Result.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestTheSkillListsEveryToolAndNeedsAYesForEachThatWrites(t *testing.T) {
	t.Parallel()
	read := read(t, skillFolder+"/SKILL.md")
	reading := toolsOf(t, mcp.New(mcp.Options{}))
	// A signed-in person has the tools of internal/mcp/write.go besides.
	all := toolsOf(t, mcp.New(mcp.Options{Person: &signin.Session{}}))
	writing := slices.DeleteFunc(all, func(name string) bool { return slices.Contains(reading, name) })
	if len(reading) == 0 || len(writing) == 0 {
		t.Fatalf("tools that read %v, that write %v", reading, writing)
	}
	for kind, want := range map[string][]string{"Read tools": reading, "Write tools": writing} {
		var listed []string
		for line := range strings.Lines(read) {
			if _, names, found := strings.Cut(line, "- **"+kind+"**"); found {
				for _, m := range codeName.FindAllStringSubmatch(names, -1) {
					listed = append(listed, m[1])
				}
			}
		}
		slices.Sort(listed)
		slices.Sort(want)
		if !slices.Equal(listed, want) {
			t.Errorf("SKILL.md lists as %q %v, want %v", kind, listed, want)
		}
	}
	_, yes, _ := strings.Cut(read, "\n## Only after a yes\n")
	yes, _, _ = strings.Cut(yes, "\n## ")
	for _, name := range writing {
		if !strings.Contains(yes, "\n- the write tool `"+name+"`") {
			t.Errorf("SKILL.md does not name the tool %q among the steps that need a yes", name)
		}
	}
	for _, step := range []string{"partition login", "--write"} {
		if !strings.Contains(read, step) {
			t.Errorf("SKILL.md does not say how a person signs in: %q is missing", step)
		}
	}
}
