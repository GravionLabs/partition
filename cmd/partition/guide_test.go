package main

import (
	"bytes"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func readText(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// commandBlocks returns, per command of the usage text, its lines.
func commandBlocks() map[string]string {
	blocks := map[string]string{}
	_, list, _ := strings.Cut(usage, "Commands:\n")
	list, _, _ = strings.Cut(list, "\n\n")
	name := ""
	for line := range strings.Lines(list) {
		if m := usageLine.FindStringSubmatch(strings.TrimRight(line, "\n")); m != nil {
			name = commandName(m[1])
		}
		blocks[name] += line
	}
	return blocks
}

var (
	usageFlag   = regexp.MustCompile(`--([a-z][a-z-]*)`)
	helpOf      = regexp.MustCompile(`(?m)^Usage of (.+):$`)
	helpFlag    = regexp.MustCompile(`(?m)^  -([a-z][a-z-]*)`)
	newFlagSet  = regexp.MustCompile(`(?:flag\.NewFlagSet|newCertFlags)\("([^"]+)"( *\+)?`)
	sectionCall = regexp.MustCompile(`section\("([^"]+)"`)
)

// Not parallel: it sets environment variables.
func TestTheUsageTextNamesTheFlagsOfEveryCommand(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	blocks := commandBlocks()
	// dispatch and worker take the flags of the log viewer, named once.
	_, footer, _ := strings.Cut(usage, "dispatch and worker also")
	footer, _, _ = strings.Cut(footer, "\n\n")
	// The verbs of settings repo have one flag set, so their lines count
	// together: add takes the keys of set, which its line calls [keys].
	repo := ""
	for name, block := range blocks {
		if strings.HasPrefix(name, "settings repo ") {
			repo += block
		}
	}
	for name := range blocks {
		if strings.HasPrefix(name, "settings repo ") {
			blocks[name] = repo
		}
	}

	reached := map[string]bool{}
	for name, block := range blocks {
		var out, errOut bytes.Buffer
		run(append(strings.Fields(name), "-h"), &out, &errOut)
		of := helpOf.FindStringSubmatch(errOut.String())
		if of == nil {
			continue // the command has no flag set
		}
		reached[of[1]] = true
		if name == "dispatch" || name == "worker" {
			block += footer
		}
		var named []string
		for _, m := range usageFlag.FindAllStringSubmatch(block, -1) {
			named = append(named, m[1])
		}
		var defined []string
		for _, m := range helpFlag.FindAllStringSubmatch(errOut.String(), -1) {
			defined = append(defined, m[1])
			if !slices.Contains(named, m[1]) {
				t.Errorf("the usage text of %q does not name --%s", name, m[1])
			}
		}
		for _, flagName := range named {
			if !slices.Contains(defined, flagName) {
				t.Errorf("the usage text of %q names --%s, which it does not define", name, flagName)
			}
		}
	}

	// Every flag set of the binary has to be one the usage text leads to.
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".go") || strings.HasSuffix(file.Name(), "_test.go") {
			continue
		}
		for _, m := range newFlagSet.FindAllStringSubmatch(readText(t, file.Name()), -1) {
			// A name that is put together is one of several commands.
			if m[2] == "" && !reached[m[1]] {
				t.Errorf("%s: no command of the usage text shows the flags of %q", file.Name(), m[1])
			}
		}
	}
	for _, name := range []string{"dispatch", "worker", "pause", "settings repo set"} {
		if !reached[name] {
			t.Errorf("the flags of %q were not compared", name)
		}
	}
}

func TestTheUsageTextDescribesEachReplayCommand(t *testing.T) {
	t.Parallel()
	const readOnly = "reads and changes nothing"
	blocks := commandBlocks()
	if block := blocks["replay check"]; !strings.Contains(block, readOnly) {
		t.Errorf("replay check is not described as read-only:\n%s", block)
	}
	block := blocks["replay start"]
	if !strings.Contains(block, "deliver the set again") || strings.Contains(block, readOnly) {
		t.Errorf("replay start is not described as a delivery:\n%s", block)
	}
}

func TestTheGuideListsTheSectionsOfStatus(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	state := protocol.ReadState{
		ReadAt:            now,
		RefusedBreakdowns: []protocol.ReadRefusedBreakdown{{Repo: "o/r", Number: 2}},
		Pauses:            []protocol.ReadPause{{Since: now, By: "alice"}},
		CostLimit:         &protocol.ReadCostLimit{Day: "2026-12-24", TimeZone: "UTC", LimitUSD: 1},
		Releases:          []protocol.ReadRelease{{Repo: "o/r", Number: 1, Open: true}},
		BlockedIssues:     []protocol.ReadBlockedIssue{},
		UnreadRepos:       []string{"o/r"},
		UnreadableRepos:   []protocol.ReadUnreadableRepo{{Repo: "o/r"}},
		UntoldReleases:    []protocol.ReadUntoldRelease{{Repo: "o/r", Pull: 90}},
		Tasks:             []protocol.ReadTask{{Repo: "o/r", Number: 1}},
		Idle:              &protocol.ReadIdle{Since: now},
		Trains:            []protocol.ReadTrain{{Repo: "o/r", Base: "main", State: protocol.TrainWaiting, Pulls: []int{1}}},
	}
	var out bytes.Buffer
	if err := printStatus(&out, state); err != nil {
		t.Fatal(err)
	}
	var printed []string
	heading := regexp.MustCompile(`(?m)^(?:(Cost) of .*|([A-Z].*) \(\d+\))$`)
	for _, m := range heading.FindAllStringSubmatch(out.String(), -1) {
		printed = append(printed, m[1]+m[2])
	}
	// The state above has to bring out every section the code can print.
	for _, m := range sectionCall.FindAllStringSubmatch(readText(t, "status.go"), -1) {
		if !slices.Contains(printed, m[1]) {
			t.Errorf("this test does not bring out the section %q", m[1])
		}
	}

	_, guide, found := strings.Cut(readText(t, "../../docs/watching.md"), "\n## Read the state\n")
	guide, _, _ = strings.Cut(guide, "\n## ")
	if !found {
		t.Fatal("docs/watching.md has no section Read the state")
	}
	var listed []string
	for _, m := range regexp.MustCompile(`(?m)^- \*\*([^*]+):\*\*`).FindAllStringSubmatch(guide, -1) {
		listed = append(listed, m[1])
	}
	if !slices.Equal(listed, printed) {
		t.Errorf("docs/watching.md lists the sections %q, partition status prints %q", listed, printed)
	}
}

func TestConfigCheckIsDescribedAlike(t *testing.T) {
	t.Parallel()
	const checked = "the repositories of the store and their users"
	for where, text := range map[string]string{
		"the usage text":   usage,
		"docs/commands.md": readText(t, "../../docs/commands.md"),
		"docs/running.md":  readText(t, "../../docs/running.md"),
	} {
		if !strings.Contains(text, checked) {
			t.Errorf("%s does not say that config check checks %s", where, checked)
		}
	}
}
