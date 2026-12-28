package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestPrintStatusNamesTheReleasePullRequestsNobodyWasToldAbout(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	state := protocol.ReadState{ReadAt: now, UntoldReleases: []protocol.ReadUntoldRelease{
		{Repo: "o/r", Pull: 90, Text: "resolve\x1b[2J it", Code: "forbidden", Reason: "GitHub refuses", Since: now.Add(-time.Minute)},
		{Repo: "o/s", Pull: 91, Text: "elsewhere", Code: "not_found", Reason: "gone", Since: now},
	}}
	var out bytes.Buffer
	if err := printStatus(&out, onlyRepo(state, "O/R")); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(), "Release pull requests that need a person, without a comment (1)",
		"o/r#90", "forbidden", "(1m0s ago)", "resolve[2J it (GitHub refuses)")
	if strings.Contains(out.String(), "o/s") {
		t.Errorf("another repository is listed:\n%s", out.String())
	}
	out.Reset()
	if err := printStatus(&out, protocol.ReadState{ReadAt: now}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "without a comment") {
		t.Errorf("a list without entries:\n%s", out.String())
	}
}
