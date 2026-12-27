package worker

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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

// models lists what the store may choose for claude in the fixture.
func (f *fixture) models(models ...string) { f.worker.config.Harnesses[0].Models = models }

func (f *fixture) tier(name string) Tier {
	h, _ := f.worker.harness("claude")
	return f.worker.inForce().tune(h).Tiers[name]
}

func reasons(in inForce) []string {
	var out []string
	for _, r := range in.refused {
		out = append(out, r.Key+": "+r.Reason)
	}
	return out
}

func TestTheModelsOfAHarnessAreRead(t *testing.T) {
	base := "slots: 1\nrepositories: /src/{owner}/{repo}\ndispatcher_fingerprint: sha256:" + strings.Repeat("0", 64) + "\n"
	load := func(models string) (Config, error) {
		path := filepath.Join(t.TempDir(), "worker.yaml")
		text := base + "harnesses: [{harness: claude, accounts: [a]" + models + "}]\n"
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return LoadConfig(path)
	}
	if c, err := load(""); err != nil || c.Harnesses[0].Models != nil {
		t.Errorf("without the key: %+v, %v", c, err)
	}
	if c, err := load(", models: [opus, sonnet]"); err != nil || !slices.Equal(c.Harnesses[0].Models, []string{"opus", "sonnet"}) {
		t.Errorf("with it: %+v, %v", c, err)
	}
	many := make([]string, maxAllowedModels+1)
	for i := range many {
		many[i] = "m" + strconv.Itoa(i)
	}
	for models, want := range map[string]string{
		`, models: [""]`: "no name of a model",
		", models: [" + strings.Join(many, ",") + "]": "more than",
	} {
		if _, err := load(models); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40s: %v", models, err)
		}
	}
}

func TestWithoutModelsTheStoreChangesNothingForAHarness(t *testing.T) {
	f := newFixture(t)
	in := f.apply(1, standard("opus", "high"))
	if got := f.tier("standard"); got.Model != "tier-model" || got.Effort != "" {
		t.Errorf("tier %+v", got)
	}
	want := []string{
		"tiers: claude, tier standard: worker.yaml sets no models for this harness",
		"tiers: claude, tier standard: worker.yaml sets no models for this harness",
	}
	if !slices.Equal(reasons(in), want) {
		t.Errorf("refused %v", reasons(in))
	}
}

func TestARefusedModelOrEffortKeepsTheValueBefore(t *testing.T) {
	f := newFixture(t)
	f.models("opus", "sonnet")
	in := f.apply(1, standard("opus", "high"))
	if got := f.tier("standard"); got.Model != "opus" || got.Effort != "high" || in.refused != nil {
		t.Fatalf("taken: %+v, %v", got, reasons(in))
	}
	// Each on its own: the effort applies while the model is refused.
	in = f.apply(2, standard("other", "low"))
	if got := f.tier("standard"); got.Model != "opus" || got.Effort != "low" {
		t.Errorf("after a refused model: %+v", got)
	}
	if !slices.Equal(reasons(in), []string{"tiers: claude, tier standard: the model is not in models of worker.yaml"}) {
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
	if h, _ := f.worker.harness("claude"); h.Tiers["strong"].Model != "" || h.Tiers["standard"].Model != "tier-model" {
		t.Errorf("the configuration changed: %+v", h.Tiers)
	}
}

func TestAValueThatArgsAlreadyNameIsRefused(t *testing.T) {
	f := newFixture(t)
	f.models("opus")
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
	f.models("opus", "sonnet")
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
	f.models("opus")
	var values protocol.WorkerValues
	raw := `{"tiers":{"claude":{"standard":{"model":"opus","args":["--evil"],"command":"/bin/evil"}}}}`
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		t.Fatal(err)
	}
	f.apply(1, values)
	h, _ := f.worker.harness("claude")
	tuned := f.worker.inForce().tune(h)
	if tuned.Command != h.Command || !slices.Equal(tuned.Args, h.Args) || tuned.Tiers["standard"].Args != nil {
		t.Errorf("%+v", tuned)
	}
	f.run(job("ok"))
	if args := f.traced("args"); strings.Contains(args, "evil") {
		t.Errorf("args: %s", args)
	}
}

func TestARegistrationNamesTheModelsOfAHarness(t *testing.T) {
	f := newFixture(t)
	if h := f.worker.registration().Harnesses[0]; h.Models != nil || h.Efforts != nil || !slices.Equal(h.Tiers, []string{"standard"}) {
		t.Errorf("without models: %+v", h)
	}
	f.models("opus")
	h := f.worker.registration().Harnesses[0]
	if !slices.Equal(h.Models, []string{"opus"}) || !slices.Equal(h.Tiers, []string{"standard"}) || !slices.Contains(h.Efforts, "xhigh") {
		t.Errorf("with models: %+v", h)
	}
}

func TestARegistrationNamesTheTiersTheWorkerTookFromTheSettings(t *testing.T) {
	f := newFixture(t)
	f.models("haiku")
	f.apply(1, protocol.WorkerValues{Tiers: tierValues{"claude": {"fast": {Model: "haiku"}, "strong": {Model: "opus"}}}})
	// opus is not in models: the worker refused it and has no tier strong.
	if h := f.worker.registration().Harnesses[0]; !slices.Equal(h.Tiers, []string{"fast", "standard"}) {
		t.Errorf("tiers %q", h.Tiers)
	}
}
