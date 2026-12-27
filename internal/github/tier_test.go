package github

import (
	"encoding/json"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

func TestTheTierLineIsReadLikeLevel(t *testing.T) {
	for _, c := range []struct{ name, body, want string }{
		{"fast", "Tier: fast", "fast"},
		{"standard", "Tier: standard", "standard"},
		{"strong with a remark", "Size: M\nTier: strong — changes the interface\nLevel: low", "strong"},
		{"list marker and backticks", "- Tier: `fast` (small)", "fast"},
		{"Windows line ends", "Size: S\r\nTier: fast\r\n", "fast"},
		{"the same twice", "Tier: fast\nTier: fast", "fast"},
		{"no line", "Size: S", "standard"},
		{"empty text", "", "standard"},
		{"empty value", "Tier:\nfast", "standard"},
		{"unknown value", "Tier: huge", "standard"},
		{"a longer word", "Tier: faster", "standard"},
		{"the template", "Tier: fast|standard|strong", "standard"},
		{"different values", "Tier: fast\nTier: strong", "standard"},
		{"within a line", "The Tier: fast", "standard"},
		{"code fence", "```\nTier: fast\n```\n", "standard"},
		{"HTML comment", "<!--\nTier: strong\n-->", "standard"},
	} {
		if got := parseTier(c.body); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTheAcceptanceCarriesTheTierOfTheIssue(t *testing.T) {
	for body, want := range map[string]string{body7 + "\n\nTier: fast — a text": "fast", body7: "standard"} {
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
		if item.Tier != want {
			t.Errorf("tier %q, want %q", item.Tier, want)
		}
	}
}
