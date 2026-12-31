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
)

const (
	skillFolder = "../skills/partition"
	// A document as the skill links it: a copy of the skill has no docs/.
	docsURL = "https://github.com/GravionLabs/partition/blob/main/docs/"
)

var (
	markdownLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	heading      = regexp.MustCompile("(?m)^#{1,6} (.+)$")
	codeName     = regexp.MustCompile("`([a-z_]+)`")
	// The target of a link written as "[name]: target".
	referenceLink = regexp.MustCompile(`(?m)^ *\[[^\]]+\]: +(\S+)`)
	codeBlock     = regexp.MustCompile("(?ms)^ *```.*?^ *```")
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

// linkProblem returns what is wrong with a link of a file of the skill, or "",
// and whether it leads into docs/. It reads this tree only, never the network.
func linkProblem(t *testing.T, file, link string) (string, bool) {
	t.Helper()
	path, fragment, _ := strings.Cut(link, "#")
	target, intoDocs := file, false
	switch document, ok := strings.CutPrefix(path, docsURL); {
	case ok:
		target, intoDocs = filepath.Join("../docs", document), true
		if inside, err := filepath.Rel("../docs", target); err != nil || !filepath.IsLocal(inside) {
			return "leaves docs/", false
		}
	case strings.Contains(path, "github.com/GravionLabs/partition"):
		return "is not " + docsURL + "<file>", false
	case strings.Contains(path, "://"):
		return "", false
	case path != "":
		target = filepath.Join(filepath.Dir(file), path)
		inside, err := filepath.Rel(skillFolder, target)
		if err != nil || !filepath.IsLocal(inside) || filepath.IsAbs(path) {
			return "leaves the folder of the skill, which a copy does not have", false
		}
	}
	if info, err := os.Stat(target); err != nil || info.IsDir() {
		return "names a file that is not there", intoDocs
	}
	if fragment == "" {
		return "", intoDocs
	}
	// A line of a code block that starts with # is no heading.
	for _, h := range heading.FindAllStringSubmatch(codeBlock.ReplaceAllString(read(t, target), ""), -1) {
		if anchor(h[1]) == fragment {
			return "", intoDocs
		}
	}
	return "names a heading that is not there", intoDocs
}

func TestEveryLinkOfTheSkillHasItsTarget(t *testing.T) {
	t.Parallel()
	intoDocs := 0
	for _, file := range filesBelow(t, skillFolder) {
		content := read(t, file)
		for _, m := range append(markdownLink.FindAllStringSubmatch(content, -1), referenceLink.FindAllStringSubmatch(content, -1)...) {
			problem, document := linkProblem(t, file, m[1])
			if problem != "" {
				t.Errorf("%s links to %s, which %s", file, m[1], problem)
			}
			if document {
				intoDocs++
			}
		}
	}
	if intoDocs == 0 {
		t.Error("no link into docs/ found")
	}
}

func TestLinkProblem(t *testing.T) {
	t.Parallel()
	file := skillFolder + "/references/issues.md"
	for _, fine := range []string{
		"state.md",
		"../SKILL.md#mcp-tools",
		"#from-another-machine",
		docsURL + "running.md",
		docsURL + "items.md#mark-an-issue-as-ready",
		"https://example.com/page",
	} {
		if problem, _ := linkProblem(t, file, fine); problem != "" {
			t.Errorf("%q: %s", fine, problem)
		}
	}
	for _, bad := range []string{
		"../../../docs/running.md",
		"../../partition/../../README.md",
		"/etc/hosts",
		"none.md",
		"state.md#none",
		docsURL + "none.md",
		docsURL + "running.md#no-such-heading",
		docsURL + "../README.md",
		"https://github.com/GravionLabs/partition/blob/release/next/docs/running.md",
	} {
		if problem, _ := linkProblem(t, file, bad); problem == "" {
			t.Errorf("%q passes", bad)
		}
	}
}

func TestTheSkillIsInstalledWithNpx(t *testing.T) {
	t.Parallel()
	_, section, _ := strings.Cut(read(t, "watching.md"), "\n## A skill for Claude Code\n")
	section, _, _ = strings.Cut(section, "\n## ")
	for _, want := range []string{
		"npx skills add GravionLabs/partition --skill partition -g",
		"npx skills update partition -g",
		"npx skills remove partition -g",
		"rm ~/.claude/skills/partition",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("watching.md does not say %q", want)
		}
	}
	if strings.Contains(section, "ln -s") {
		t.Error("watching.md still installs the skill as a link")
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

func TestTheSkillListsEveryTool(t *testing.T) {
	t.Parallel()
	want := toolsOf(t, mcp.New(mcp.Options{}))
	if len(want) == 0 {
		t.Fatal("the MCP server has no tools")
	}
	var listed []string
	for line := range strings.Lines(read(t, skillFolder+"/SKILL.md")) {
		if _, names, found := strings.Cut(line, "- **Tools**"); found {
			for _, m := range codeName.FindAllStringSubmatch(names, -1) {
				listed = append(listed, m[1])
			}
		}
	}
	slices.Sort(listed)
	slices.Sort(want)
	if !slices.Equal(listed, want) {
		t.Errorf("SKILL.md lists the tools %v, want %v", listed, want)
	}
}
