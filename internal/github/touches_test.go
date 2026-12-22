package github

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

func TestTheTouchesLineIsReadLikeRequires(t *testing.T) {
	for _, c := range []struct {
		name, body string
		want       []string
	}{
		{"paths", "Touches: internal/github/, docs/flow.md", []string{"internal/github/", "docs/flow.md"}},
		{"list marker, ./ and backticks", "- Touches:  `./a/b.go` ,./c.go  ", []string{"a/b.go", "c.go"}},
		{"text in brackets", "Touches: a.go (new, the parser), b/ [maybe], (all tests)", []string{"a.go", "b/"}},
		{"brackets of a path", "Touches: app/[id]/page.tsx, app/(shop)/a.ts", []string{"app/[id]/page.tsx", "app/(shop)/a.ts"}},
		{"an open bracket", "Touches: a.go (and more, b.go", []string{"a.go"}},
		{"prose and repeats", "Touches: a.go, the whole package, a.go,", []string{"a.go"}},
		{"code fence", "```\nTouches: a.go\n```\n", nil},
		{"HTML comment", "<!--\nTouches: a.go\n-->", nil},
		{"no line", "It touches: a.go", nil},
	} {
		if got := parseTouches(c.body); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTheAcceptanceCarriesThePathsOfTheIssue(t *testing.T) {
	for body, want := range map[string][]string{
		body7 + "\n\nTouches: `./internal/a.go`, docs/": {"internal/a.go", "docs/"},
		body7: nil,
	} {
		f := newFake(t)
		f.ready(body)
		f.pulls()
		s, log := newSource(t, f)
		reconcile(t, s)
		if len(log.events) != 1 || log.events[0].Type != events.ItemAccepted {
			t.Fatalf("events %q, want the acceptance", log.keys())
		}
		var item events.Item
		if err := json.Unmarshal(log.events[0].Payload, &item); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(item.Paths, want) {
			t.Errorf("paths %q, want %q", item.Paths, want)
		}
	}
}
