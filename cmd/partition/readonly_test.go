package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/report"
)

// changingCommands are the commands of the usage text that change something in
// at least one form. A new command goes here or in report.ReadOnlyCommands.
var changingCommands = []string{
	"cert ca", "cert init", "cert server", "config import", "db backup", "db migrate", "demo load", "dispatch",
	"issue ready", "item resume", "item revert", "item take", "labels rename",
	"notify test", "pause", "priority", "redbase", "refine discard", "refine start", "release approve",
	"release continue", "release redeploy", "release start", "release stop", "release withdraw", "replay start", "replay stop", "restart",
	"settings backup", "settings cost-limit", "settings flow", "settings labels", "settings repo add",
	"settings repo off", "settings repo on", "settings repo remove", "settings repo set", "settings schedule",
	"settings targets", "settings task", "settings worker", "settings worker-defaults", "slots", "task dismiss",
	"task start", "token create", "token create-read", "token revoke", "token revoke-read", "unpause", "update",
	"user create", "user disable", "user enable", "user grant", "user link", "user link-github", "user rename", "user revoke",
	"user unlink", "user unlink-github", "worker", "worker kept remove",
}

func TestEveryCommandIsReadOnlyOrChangesSomething(t *testing.T) {
	t.Parallel()
	var commands []string
	for _, m := range usageLine.FindAllStringSubmatch(usage, -1) {
		commands = append(commands, commandName(m[1]))
	}
	known := slices.Concat(report.ReadOnlyCommands, changingCommands)
	for _, name := range commands {
		if !slices.Contains(known, name) {
			t.Errorf("%q is new: add it to report.ReadOnlyCommands when it only reads, else to changingCommands", name)
		}
	}
	for _, name := range known {
		if !slices.Contains(commands, name) {
			t.Errorf("%q is listed, but the usage text has no such command", name)
		}
	}
	for _, name := range report.ReadOnlyCommands {
		if slices.Contains(changingCommands, name) {
			t.Errorf("%q is listed as only reading and as changing something", name)
		}
	}
}

func TestTheDocsOfTheReportListTheCommandsThatOnlyRead(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../../docs/report.md")
	if err != nil {
		t.Fatal(err)
	}
	_, list, found := strings.Cut(string(page), "the commands that only read (")
	list, _, closed := strings.Cut(list, ")")
	if !found || !closed {
		t.Fatal("docs/report.md has no list of the commands that only read")
	}
	var documented []string
	for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(list, -1) {
		documented = append(documented, m[1])
	}
	if !slices.Equal(documented, report.ReadOnlyCommands) {
		t.Errorf("docs/report.md lists %v, the report %v", documented, report.ReadOnlyCommands)
	}
}
