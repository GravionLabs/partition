package docs_test

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// TestTheSecurityPageNamesWhatIsEnforced holds security.md to the rules it
// must not lose.
func TestTheSecurityPageNamesWhatIsEnforced(t *testing.T) {
	t.Parallel()
	page := read(t, "security.md")
	for _, want := range []string{"`" + flow.RefusedWorkflowFiles + "`", "ready mark", "fencing token", "pinned certificate"} {
		if !strings.Contains(page, want) {
			t.Errorf("security.md does not name %q", want)
		}
	}
}

// TestEachBoundaryOfTheSecurityPageSaysBoth holds every boundary to a list of
// what is enforced, each with a link to a section, and one of what is not.
func TestEachBoundaryOfTheSecurityPageSaysBoth(t *testing.T) {
	t.Parallel()
	page := read(t, "security.md")
	for _, boundary := range []string{"GitHub", "Dispatcher", "Worker", "Session", "Display"} {
		_, section, found := strings.Cut(page, "\n## "+boundary+"\n")
		if !found {
			t.Errorf("security.md has no boundary %q", boundary)
			continue
		}
		section, _, _ = strings.Cut(section, "\n## ")
		enforced, open, found := strings.Cut(section, "\n### Not enforced\n")
		_, enforced, both := strings.Cut(enforced, "\n### Enforced\n")
		if !found || !both || !strings.Contains(open, "\n- ") || !strings.Contains(enforced, "\n- ") {
			t.Errorf("%s: want a list under Enforced and one under Not enforced", boundary)
			continue
		}
		for line := range strings.Lines(enforced) {
			if strings.HasPrefix(line, "- ") && !strings.Contains(line, ".md#") {
				t.Errorf("%s: no link to a section in %q", boundary, line)
			}
		}
	}
	_, session, _ := strings.Cut(page, "\n## Session\n")
	_, session, _ = strings.Cut(session, "\n### Not enforced\n")
	session, _, _ = strings.Cut(session, "\n## ")
	for _, want := range []string{"**The environment of a session**", "**The logins of a session**", "**The network of a session**"} {
		if !strings.Contains(session, want) {
			t.Errorf("security.md does not name as not enforced %q", want)
		}
	}
}

// TestTheLinksOfTheSecurityPageLeadToSections checks that each linked section
// exists.
func TestTheLinksOfTheSecurityPageLeadToSections(t *testing.T) {
	t.Parallel()
	links := markdownLink.FindAllStringSubmatch(read(t, "security.md"), -1)
	if len(links) == 0 {
		t.Fatal("security.md has no link")
	}
	for _, link := range links {
		file, fragment, has := strings.Cut(link[1], "#")
		text := read(t, file)
		if !has {
			continue
		}
		found := false
		for _, h := range heading.FindAllStringSubmatch(text, -1) {
			found = found || anchor(h[1]) == fragment
		}
		if !found {
			t.Errorf("%s has no section #%s", file, fragment)
		}
	}
}

func TestTheReadmeLinksTheSecurityPage(t *testing.T) {
	t.Parallel()
	if !strings.Contains(read(t, "../README.md"), "](docs/security.md)") {
		t.Error("README.md does not link docs/security.md")
	}
}
