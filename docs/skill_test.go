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

func TestTheSkillCoversAcceptingAndRefining(t *testing.T) {
	t.Parallel()
	skill := read(t, skillFolder+"/SKILL.md")
	front, body, _ := strings.Cut(strings.TrimPrefix(skill, "---\n"), "\n---\n")
	for _, word := range []string{"accepting an issue", "refining"} {
		if !strings.Contains(front, word) {
			t.Errorf("the description of SKILL.md does not name %q", word)
		}
	}
	_, table, _ := strings.Cut(body, "\n## Where to look\n")
	table, _, _ = strings.Cut(table, "\n## ")
	if !strings.Contains(table, "| Accepting an issue, why one is not taken, refining, and both from another machine | [issues.md](references/issues.md) |") {
		t.Error("the table of SKILL.md does not lead to references/issues.md")
	}
	reference := read(t, skillFolder+"/references/issues.md")
	for _, want := range []string{
		"partition issue ready <owner/repo#n>",
		"partition issue ready --check <owner/repo#n>",
		"partition refine start <owner/repo>",
		"partition refine show <owner/repo>",
		"partition refine discard <owner/repo>",
		"The accept label comes from the store",
		"Set no label and no ready mark by hand",
		"An edit of the issue text voids the mark",
		"ssh <server> 'export \"$(grep \"^PARTITION_DATABASE_URL=\"",
	} {
		if !strings.Contains(reference, want) {
			t.Errorf("references/issues.md lacks %q", want)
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

func TestTheSkillNamesWhatNeedsAYes(t *testing.T) {
	t.Parallel()
	_, list, found := strings.Cut(read(t, skillFolder+"/SKILL.md"), "\n## Only after a yes\n")
	if !found {
		t.Fatal("SKILL.md does not say what needs a yes")
	}
	list, _, _ = strings.Cut(list, "\n## ")
	for _, step := range []string{"stop", "restart", "update", "unpause", "giving back", "adding a repository", "accepting an issue", "starting a refine run", "discarding a refine run"} {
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
