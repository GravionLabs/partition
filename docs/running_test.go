package docs_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// subjects are the pages a subject of a running instance has, each with the
// anchors of some of its sections.
var subjects = map[string][]string{
	"updating.md":             {"update", "update-with-one-command", "the-way-back", "move-a-worker"},
	"items.md":                {"take-an-item-over", "give-a-handed-over-item-back", "take-a-merge-back", "see-the-findings-of-an-item"},
	"queue.md":                {"pause", "priority-of-an-issue", "limit-the-slots-of-a-worker", "daily-cost-limit"},
	"watching.md":             {"read-the-state", "health", "ask-from-a-coding-agent", "notifications"},
	"services.md":             {"run-as-services"},
	"container.md":            {"the-dispatcher-in-a-container"},
	"logs.md":                 {"logs-seq-on-server", "send-the-log-lines"},
	"releases.md":             {"releases", "withdraw-a-release", "a-release-candidate", "try-a-candidate"},
	"gate.md":                 {"the-gate", "heavy-tests-take-turns"},
	"web-app.md":              {"web-app", "first-steps"},
	"web-app-control-room.md": {"the-control-room", "the-board", "the-workers", "the-tasks"},
	"web-app-items.md":        {"the-page-of-an-item", "all-items", "the-intake"},
	"web-app-dashboard.md":    {"the-dashboard", "the-releases"},
	"web-app-settings.md":     {"settings", "the-flows"},
	"web-setup.md":            {"certificates-for-browsers", "install-the-ca-on-a-device", "sign-in-keycloak-on-server", "web-listener", "open-the-app"},
}

func TestEachSubjectHasAPageOfItsOwn(t *testing.T) {
	t.Parallel()
	running := read(t, "running.md")
	// The guide is the short way to a running instance.
	if lines := strings.Count(running, "\n"); lines > 500 {
		t.Errorf("running.md has %d lines, at most 500", lines)
	}
	kept := anchorsOf(running)
	for _, want := range []string{"prerequisites", "a-demo", "install-from-a-release", "1-database-on-server", "2-certificate-on-server", "3-the-user-the-repository-and-the-tokens", "4-configuration", "5-start-the-dispatcher-on-server", "stop", "remove"} {
		if !slices.Contains(kept, want) {
			t.Errorf("running.md has no section %s", want)
		}
	}
	agents, documents := read(t, "../AGENTS.md"), read(t, "agents-md-refs/documents.md")
	for page, sections := range subjects {
		if !strings.Contains(running, "]("+page+")") {
			t.Errorf("running.md does not link to %s", page)
		}
		if !strings.Contains(documents, "`docs/"+page+"`") {
			t.Errorf("agents-md-refs/documents.md does not name docs/%s", page)
		}
		anchors := anchorsOf(read(t, page))
		for _, section := range sections {
			if !slices.Contains(anchors, section) {
				t.Errorf("%s has no section %s", page, section)
			}
			if slices.Contains(kept, section) {
				t.Errorf("running.md has the section %s of %s too", section, page)
			}
		}
	}
	if !strings.Contains(agents, "A feature documents itself on the page of its subject") {
		t.Error("AGENTS.md does not say where a feature documents itself")
	}
}

// The manual of the web app is split into pages by subject: web-app.md is the
// entry and links to each.
func TestTheManualOfTheWebAppLinksToEachOfItsPages(t *testing.T) {
	t.Parallel()
	entry := read(t, "web-app.md")
	for _, page := range manualPages(t)[1:] {
		if !strings.Contains(entry, "]("+page+")") {
			t.Errorf("web-app.md does not link to %s", page)
		}
	}
}

// manualPages lists the pages of the manual of the web app, the entry first.
func manualPages(t *testing.T) []string {
	t.Helper()
	found, err := filepath.Glob("web-app-*.md")
	if err != nil || len(found) == 0 {
		t.Fatalf("no page of the manual: %v", err)
	}
	return append([]string{"web-app.md"}, found...)
}

// The certificates and the sign-in have a page of their own, in the order of
// the installation; web-app.md keeps the app.
func TestTheSetupOfTheWebAppHasAPageOfItsOwn(t *testing.T) {
	t.Parallel()
	setup := anchorsOf(read(t, "web-setup.md"))
	last := -1
	for _, section := range []string{"certificates-for-browsers", "sign-in-keycloak-on-server", "web-listener", "open-the-app"} {
		at := slices.Index(setup, section)
		if at <= last {
			t.Errorf("web-setup.md has no section %s after the one before", section)
		}
		last = at
	}
	for _, page := range manualPages(t) {
		app := anchorsOf(read(t, page))
		for _, section := range setup {
			if slices.Contains(app, section) {
				t.Errorf("%s has the section %s of web-setup.md too", page, section)
			}
		}
	}
}
