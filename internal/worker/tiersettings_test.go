package worker

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

type tierValues = map[string]map[string]protocol.TierValues

// standard is the settings of the standard tier of claude.
func standard(model, effort string) protocol.WorkerValues {
	return protocol.WorkerValues{Tiers: tierValues{"claude": {"standard": {Model: model, Effort: effort}}}}
}

func (f *fixture) tier(name string) protocol.TierValues {
	h, _ := f.worker.harness("claude")
	tier := f.worker.tune(h, f.worker.inForce()).Tiers[name]
	return protocol.TierValues{Model: tier.Model, Effort: tier.Effort}
}

func reasons(in inForce) []string {
	var out []string
	for _, r := range in.refused {
		out = append(out, r.Key+": "+r.Reason)
	}
	return out
}

func TestARefusedModelOrEffortKeepsTheValueBefore(t *testing.T) {
	f := newFixture(t)
	in := f.apply(1, standard("opus", "high"))
	if got := f.tier("standard"); got.Model != "opus" || got.Effort != "high" || in.refused != nil {
		t.Fatalf("taken: %+v, %v", got, reasons(in))
	}
	// Each on its own: the effort applies while the model is refused.
	in = f.apply(2, standard("--other", "low"))
	if got := f.tier("standard"); got.Model != "opus" || got.Effort != "low" {
		t.Errorf("after a refused model: %+v", got)
	}
	if !slices.Equal(reasons(in), []string{"tiers: claude, tier standard: the model is not one plain name"}) {
		t.Errorf("refused %v", reasons(in))
	}
	in = f.apply(3, standard("sonnet", "enormous"))
	if got := f.tier("standard"); got.Model != "sonnet" || got.Effort != "low" {
		t.Errorf("after an unknown effort: %+v", got)
	}
	if !slices.Equal(reasons(in), []string{"tiers: claude, tier standard: the harness does not know the effort"}) {
		t.Errorf("refused %v", reasons(in))
	}
	// Without a value of the store the file counts again.
	f.apply(4, protocol.WorkerValues{})
	if got := f.tier("standard"); got.Model != "tier-model" || got.Effort != "" {
		t.Errorf("removed: %+v", got)
	}
	// A tier the file does not name is taken, and a harness it lacks is not.
	in = f.apply(5, protocol.WorkerValues{Tiers: tierValues{"claude": {"strong": {Model: "opus"}}, "absent": {"strong": {Model: "opus"}}}})
	if got := f.tier("strong"); got.Model != "opus" {
		t.Errorf("new tier: %+v", got)
	}
	if !slices.Equal(reasons(in), []string{"tiers: absent, tier strong: worker.yaml has no such harness"}) {
		t.Errorf("refused %v", reasons(in))
	}
	if h, _ := f.worker.harness("claude"); len(h.Tiers) != 1 || h.Tiers["standard"].Model != "tier-model" {
		t.Errorf("the configuration changed: %+v", h.Tiers)
	}
}

func TestAValueThatArgsAlreadyNameIsRefused(t *testing.T) {
	f := newFixture(t)
	f.worker.config.Harnesses[0].Args = []string{"--model=x", "--effort", "low"}
	in := f.apply(1, standard("opus", "high"))
	if got := f.tier("standard"); got.Model != "tier-model" || got.Effort != "" {
		t.Errorf("tier %+v", got)
	}
	want := []string{
		"tiers: claude, tier standard: args of worker.yaml name the model",
		"tiers: claude, tier standard: args of worker.yaml name the effort",
	}
	if !slices.Equal(reasons(in), want) {
		t.Errorf("refused %v", reasons(in))
	}
}

func TestTheRefusalsOfTiersFitARegistration(t *testing.T) {
	f := newFixture(t)
	tiers := map[string]protocol.TierValues{}
	for i := range 40 {
		tiers[strings.Repeat("t", 60)+strconv.Itoa(i)] = protocol.TierValues{Model: "m"}
	}
	f.apply(1, protocol.WorkerValues{Tiers: tierValues{strings.Repeat("h", 60): tiers, strings.Repeat("ä", 64): tiers}})
	req := f.worker.registration()
	if len(req.Refused) != maxTierRefusals {
		t.Fatalf("%d refusals", len(req.Refused))
	}
	if _, err := protocol.Encode(req); err != nil {
		t.Error(err)
	}
}

func TestANewModelHoldsFromTheNextSessionOn(t *testing.T) {
	f := newFixture(t)
	f.apply(1, standard("opus", "high"))
	before := f.worker.inForce()
	f.apply(2, standard("sonnet", "low"))
	// The session that started before the change keeps what it started with.
	f.worker.runJob(context.Background(), job("ok"), before)
	if args := f.traced("args"); !strings.Contains(args, "--model\nopus") || !strings.Contains(args, "--effort\nhigh") {
		t.Errorf("running session: %s", args)
	}
	f.run(job("ok"))
	if args := f.traced("args"); !strings.Contains(args, "--model\nsonnet") || !strings.Contains(args, "--effort\nlow") {
		t.Errorf("next session: %s", args)
	}
}

func TestTheStoreCannotSetArgumentsOrACommand(t *testing.T) {
	f := newFixture(t)
	var values protocol.WorkerValues
	raw := `{"tiers":{"claude":{"standard":{"model":"opus","args":["--evil"],"command":"/bin/evil"}}}}`
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		t.Fatal(err)
	}
	f.apply(1, values)
	h, _ := f.worker.harness("claude")
	tuned := f.worker.tune(h, f.worker.inForce())
	if tuned.Command != h.Command || !slices.Equal(tuned.Args, h.Args) || tuned.Tiers["standard"].Args != nil {
		t.Errorf("%+v", tuned)
	}
	f.run(job("ok"))
	if args := f.traced("args"); strings.Contains(args, "evil") {
		t.Errorf("args: %s", args)
	}
}

func TestARegistrationNamesTheTiersAndEffortsOfAHarness(t *testing.T) {
	f := newFixture(t)
	h := f.worker.registration().Harnesses[0]
	if !slices.Equal(h.Tiers, []string{"fast", "standard", "strong"}) || !slices.Equal(h.Efforts, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Errorf("%+v", h)
	}
	f.apply(1, protocol.WorkerValues{Tiers: tierValues{"claude": {"deep": {Model: "opus"}, "refused": {Model: "two words"}}}})
	if h := f.worker.registration().Harnesses[0]; !slices.Equal(h.Tiers, []string{"deep", "fast", "standard", "strong"}) {
		t.Errorf("tiers %q", h.Tiers)
	}
}

func TestATierWithoutAModelHasTheBuiltInOne(t *testing.T) {
	low := Tier{Model: "haiku", Effort: "low"}
	for name, tt := range map[string]struct {
		file  map[string]Tier
		args  []string
		store map[string]protocol.TierValues
		want  map[string]Tier
	}{
		"nothing set": {want: map[string]Tier{"fast": low, "standard": {Model: "sonnet"}, "strong": {Model: "opus"}}},
		"the file": {file: map[string]Tier{"fast": {Model: "x"}, "standard": {Effort: "max"}},
			want: map[string]Tier{"fast": {Model: "x"}, "standard": {Model: "sonnet", Effort: "max"}, "strong": {Model: "opus"}}},
		"the store over the file": {file: map[string]Tier{"fast": {Model: "x", Effort: "high"}},
			store: map[string]protocol.TierValues{"fast": {Model: "y"}, "strong": {Effort: "max"}},
			want:  map[string]Tier{"fast": {Model: "y", Effort: "high"}, "standard": {Model: "sonnet"}, "strong": {Model: "opus", Effort: "max"}}},
		"args that name the model": {args: []string{"--model", "x"}, want: map[string]Tier{"fast": {}, "standard": {}, "strong": {}}},
		"args that name the effort": {args: []string{"--effort", "max"},
			want: map[string]Tier{"fast": {Model: "haiku"}, "standard": {Model: "sonnet"}, "strong": {Model: "opus"}}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.worker.config.Harnesses[0].Tiers, f.worker.config.Harnesses[0].Args = tt.file, tt.args
			in := f.apply(1, protocol.WorkerValues{Tiers: tierValues{"claude": tt.store}})
			h, _ := f.worker.harness("claude")
			if got := f.worker.tune(h, in).Tiers; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("%+v, want %+v", got, tt.want)
			}
		})
	}
}
