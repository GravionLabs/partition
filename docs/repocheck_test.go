package docs_test

import (
	"regexp"
	"strings"
	"testing"
)

// Every line of partition repo check links to a section that is there.
func TestTheSectionsTheRepositoryCheckLinksTo(t *testing.T) {
	t.Parallel()
	links := regexp.MustCompile(`(?m)^\tdoc\w+ += "([^"#]+)#([^"]+)"$`).
		FindAllStringSubmatch(read(t, "../internal/dispatcher/repocheck.go"), -1)
	if len(links) < 9 {
		t.Fatalf("only %d links found", len(links))
	}
	heading := regexp.MustCompile(`(?m)^#+ (.+)$`)
	for _, link := range links {
		found := false
		for _, h := range heading.FindAllStringSubmatch(read(t, link[1]), -1) {
			found = found || anchor(strings.TrimSpace(h[1])) == link[2]
		}
		if !found {
			t.Errorf("docs/%s has no section %s", link[1], link[2])
		}
	}
}
