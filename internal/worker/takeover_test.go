package worker

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

const movedKeys = `slots: 4
shares: [{repo: acme/shop, slots: 2}]
lend: false
time_limit: 90m
grace: 1h
harnesses:
  - harness: claude
    accounts: [a]
    args: [--permission-mode, auto]
    tiers:
      fast: {model: haiku, effort: low}
      strong: {model: opus, args: [--verbose]}
`

func values(t *testing.T, text string) protocol.WorkerValues {
	t.Helper()
	var v protocol.WorkerValues
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestTheTakeoverAddsWhatTheStoreDoesNotHave(t *testing.T) {
	for name, tt := range map[string]struct {
		file, defaults, own, want string
		kept                      []string
	}{
		"an empty store": {file: movedKeys, defaults: `{}`, own: `{}`,
			want: `{"slots":4,"shares":[{"repo":"acme/shop","slots":2}],"lend":false,"time_limit":"1h30m","grace":"1h",` +
				`"tiers":{"claude":{"fast":{"model":"haiku","effort":"low"},"strong":{"model":"opus"}}}}`},
		"own values and defaults stay": {file: movedKeys,
			defaults: `{"grace":"5m","tiers":{"claude":{"fast":{"effort":"high"}}}}`,
			own:      `{"slots":2,"tiers":{"claude":{"strong":{"model":"sonnet","effort":"max"}}}}`,
			want: `{"slots":2,"shares":[{"repo":"acme/shop","slots":2}],"lend":false,"time_limit":"1h30m",` +
				`"tiers":{"claude":{"fast":{"model":"haiku"},"strong":{"model":"sonnet","effort":"max"}}}}`,
			kept: []string{"slots", "grace", "tiers.claude.fast.effort", "tiers.claude.strong.model"}},
		"a file without moved keys": {file: "", defaults: `{}`, own: `{"slots":2}`, want: `{"slots":2}`},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := loadFile(t, tt.file)
			if err != nil {
				t.Fatal(err)
			}
			next, kept, err := c.TakeOver(values(t, tt.defaults), values(t, tt.own))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(next, values(t, tt.want)) || !slices.Equal(kept, tt.kept) {
				got, _ := json.Marshal(next)
				t.Errorf("%s, kept %v", got, kept)
			}
		})
	}
}

func TestTheTakeoverChangesNothingInOperation(t *testing.T) {
	f := newFixture(t)
	f.with(movedKeys)
	before := f.worker.inForce()
	h, _ := f.worker.harness("claude")
	tiers := f.worker.tune(h, before).Tiers
	next, _, err := f.worker.config.TakeOver(protocol.WorkerValues{}, protocol.WorkerValues{})
	if err != nil {
		t.Fatal(err)
	}
	// The file without the keys that moved.
	f.with("harnesses: [{harness: claude, accounts: [a], args: [--permission-mode, auto], tiers: {strong: {args: [--verbose]}}}]\n")
	after := f.apply(1, next)
	if after.slots != before.slots || !slices.Equal(after.shares, before.shares) || after.lend != before.lend ||
		after.timeLimit != before.timeLimit || after.grace != before.grace || after.refused != nil {
		t.Errorf("%+v, before %+v", after, before)
	}
	h, _ = f.worker.harness("claude")
	if got := f.worker.tune(h, after).Tiers; !reflect.DeepEqual(got, tiers) {
		t.Errorf("%+v, before %+v", got, tiers)
	}
}

func TestTheTakeoverRefusesWhatTheStoreDoesNotTake(t *testing.T) {
	for name, tt := range map[string]struct{ file, defaults, want string }{
		"shares above the slots of the store": {file: movedKeys, defaults: `{"slots":1}`, want: "above slots"},
		"a model of two words": {file: "harnesses: [{harness: claude, accounts: [a], tiers: {strong: {model: a b}}}]\n",
			defaults: `{}`, want: "not one plain name"},
	} {
		c, err := loadFile(t, tt.file)
		if err != nil {
			t.Fatal(err)
		}
		if next, _, err := c.TakeOver(values(t, tt.defaults), protocol.WorkerValues{}); err == nil || !strings.Contains(err.Error(), tt.want) || next.Slots != nil {
			t.Errorf("%s: %+v, %v", name, next, err)
		}
	}
}
