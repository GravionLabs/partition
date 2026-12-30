package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/train"
)

const testedRun = "https://github.com/GravionLabs/partition/actions/runs/5"

// noLog keeps no event.
type noLog struct{ events.Log }

func (noLog) AppendEvent(context.Context, store.NewEvent) (int64, bool, error) { return 1, false, nil }

// gateReactor merges on a fake code host with pull request 12, whose head has
// passed the step.
func gateReactor(t *testing.T, step string) (*Reactor, *fake.CodeHost, *logBuffer) {
	t.Helper()
	host, log := fake.NewCodeHost(noLog{}), &logBuffer{}
	if err := host.Push(t.Context(), ref(7), 12, headA, "agent/7-delivery"); err != nil {
		t.Fatal(err)
	}
	host.SetGate(repo, 12, step, events.ConclusionSuccess)
	clock := &fakeClock{now: start}
	return &Reactor{host: host, gate: host, now: clock.Now, log: slog.New(slog.NewTextHandler(log, nil)), gateWaits: map[string]gateWait{}, trainCI: map[string]time.Time{}}, host, log
}

func (r *Reactor) mergeLight(t *testing.T, change func(*mergeRequest)) (string, flow.MergeOutcome) {
	t.Helper()
	m := approvedA
	m.awaits = func() bool { return r.fullGate().wait("merge") }
	change(&m)
	return r.merger().merge(t.Context(), ref(7), m)
}

func byTrain(m *mergeRequest) { m.Train = &flow.TrainRules{} }

// outOfTrain is a merge a tested train carries out.
func outOfTrain(m *mergeRequest) {
	byTrain(m)
	m.trainRun = testedRun
}

func TestOnlyAGreenTrainVerifiesALightHead(t *testing.T) {
	t.Parallel()
	r, host, _ := gateReactor(t, events.GateLight)
	if typ, o := r.mergeLight(t, outOfTrain); typ != flow.EventMergeDone {
		t.Fatalf("merge = %s %+v", typ, o)
	}
	// One status, on the head, with the run, and before the merge.
	if got, want := host.Verified(), []fake.Verified{{Commit: headA, Run: testedRun}}; !slices.Equal(got, want) {
		t.Errorf("verified %+v, want %+v", got, want)
	}
	if got := host.FullGates(); len(got) != 0 {
		t.Errorf("the whole gate runs on %v", got)
	}

	for name, c := range map[string]struct {
		step, checks string
		change       func(*mergeRequest)
		typ          string
	}{
		"the gate of CI, out of a train": {events.GateFull, "success", outOfTrain, flow.EventMergeDone},
		"the gate of CI, direct":         {events.GateFull, "success", func(*mergeRequest) {}, flow.EventMergeDone},
		"a red head":                     {events.GateLight, "failure", outOfTrain, flow.EventMergeRefused},
		"neither step has passed":        {"", "", outOfTrain, flow.EventMergeRefused},
		"another head than the approved": {events.GateLight, "success", func(m *mergeRequest) { outOfTrain(m); m.Head = headB }, flow.EventMergeRefused},
	} {
		r, host, _ := gateReactor(t, c.step)
		host.SetGate(repo, 12, c.step, c.checks)
		if typ, o := r.mergeLight(t, c.change); typ != c.typ {
			t.Errorf("%s: merge = %s %+v, want %s", name, typ, o, c.typ)
		}
		if got := host.Verified(); len(got) != 0 {
			t.Errorf("%s: verified %+v", name, got)
		}
	}
}

// brokenGate refuses the commit status.
type brokenGate struct{ GateHost }

func (brokenGate) SetVerified(context.Context, string, string, string) error {
	return errors.New("HTTP 500")
}

func TestAHeadIsNotMergedWithoutItsStatus(t *testing.T) {
	t.Parallel()
	r, host, _ := gateReactor(t, events.GateLight)
	r.gate = brokenGate{host}
	if typ, o := r.mergeLight(t, outOfTrain); typ != flow.EventMergeFailed || !strings.Contains(o.Error, "HTTP 500") || len(host.Merges()) != 0 {
		t.Errorf("merge = %s %+v, merges %v", typ, o, host.Merges())
	}
	r.gate = nil
	if typ, _ := r.mergeLight(t, outOfTrain); typ != flow.EventMergeFailed || len(host.Merges()) != 0 {
		t.Errorf("without a code host: %s", typ)
	}
}

// A light head gets on a train only while the app may write the status.
func TestALightHeadBoardsOnlyWithTheRight(t *testing.T) {
	t.Parallel()
	r, host, log := gateReactor(t, events.GateLight)
	r.trains = host
	boarded := 0
	boards := func(m *mergeRequest) {
		byTrain(m)
		m.board = func(string, bool) { boarded++ }
	}
	if typ, o := r.mergeLight(t, boards); typ != "" || boarded != 1 || len(host.FullGates()) != 0 {
		t.Fatalf("with the right: %q %+v, boarded %d, whole gate on %v", typ, o, boarded, host.FullGates())
	}

	host.NoStatusRight(true)
	for range 2 {
		if typ, o := r.mergeLight(t, boards); typ != "" || boarded != 1 {
			t.Fatalf("without the right: %q %+v, boarded %d", typ, o, boarded)
		}
	}
	if got := host.FullGates(); !slices.Equal(got, []int{12}) {
		t.Errorf("the whole gate runs on %v", got)
	}
	if n := strings.Count(log.String(), "Commit statuses: write"); n != 1 {
		t.Errorf("the log says %d times what is missing: %s", n, log)
	}
	// CI has run the whole gate.
	host.SetGate(repo, 12, events.GateFull, events.ConclusionSuccess)
	if typ, o := r.mergeLight(t, boards); typ != "" || boarded != 2 || len(host.Verified()) != 0 {
		t.Errorf("after the gate: %q %+v, boarded %d, verified %v", typ, o, boarded, host.Verified())
	}
}

func TestADirectMergeWaitsForTheGateOfCI(t *testing.T) {
	t.Parallel()
	r, host, log := gateReactor(t, events.GateLight)
	direct := func(*mergeRequest) {}
	if typ, o := r.mergeLight(t, direct); typ != "" || len(host.Merges()) != 0 || !slices.Equal(host.FullGates(), []int{12}) {
		t.Fatalf("merge = %q %+v, whole gate on %v", typ, o, host.FullGates())
	}
	// It needs no right, so nothing is missing.
	if strings.Contains(log.String(), "Commit statuses") {
		t.Errorf("the log: %s", log)
	}
	if !r.fullGate().stillWaits("merge") {
		t.Error("the merge is read again at once")
	}
	clock := &fakeClock{now: start.Add(fullGateRead)}
	r.now = clock.Now
	if r.fullGate().stillWaits("merge") {
		t.Error("the merge is not read again")
	}
	if typ, _ := r.mergeLight(t, direct); typ != "" {
		t.Errorf("the second read: %q", typ)
	}
	clock.Advance(fullGateLimit)
	if typ, o := r.mergeLight(t, direct); typ != flow.EventMergeFailed || !strings.Contains(o.Error, "#12") {
		t.Errorf("after the limit: %q %+v", typ, o)
	}
	// The next request waits anew, and a green gate ends the wait.
	if typ, _ := r.mergeLight(t, direct); typ != "" {
		t.Errorf("the next request: %q", typ)
	}
	host.SetGate(repo, 12, events.GateFull, events.ConclusionSuccess)
	if typ, o := r.mergeLight(t, direct); typ != flow.EventMergeDone || len(host.Verified()) != 0 {
		t.Errorf("after the gate: %q %+v, verified %v", typ, o, host.Verified())
	}
}

func TestAWithdrawnMergeStartsNoGate(t *testing.T) {
	t.Parallel()
	r, host, _ := gateReactor(t, events.GateLight)
	typ, _ := r.mergeLight(t, func(m *mergeRequest) { m.withdrawn = func(context.Context) (bool, error) { return true, nil } })
	if typ != flow.EventMergeRefused || len(host.FullGates()) != 0 || len(host.Merges()) != 0 {
		t.Errorf("merge = %q, whole gate on %v, merges %v", typ, host.FullGates(), host.Merges())
	}
}

func TestJudgeGate(t *testing.T) {
	t.Parallel()
	light := open(headA, "success")
	light.Gate = events.GateLight
	with := func(change func(*events.PullState)) events.PullState {
		s := light
		change(&s)
		return s
	}
	for name, c := range map[string]struct {
		state        events.PullState
		byTrain, may bool
		want         gateAnswer
	}{
		"a train with the right":    {light, true, true, gateGoes},
		"a train without the right": {light, true, false, gateLabels},
		"no train":                  {light, false, true, gateLabels},
		"CI still runs":             {with(func(s *events.PullState) { s.Checks = "" }), false, false, gateRuns},
		"the whole gate is there":   {with(func(s *events.PullState) { s.Gate = events.GateFull }), false, false, gateGoes},
		"neither is there":          {with(func(s *events.PullState) { s.Gate = "" }), false, false, gateGoes},
		"red":                       {with(func(s *events.PullState) { s.Checks = "failure" }), false, false, gateGoes},
		"a conflict":                {with(func(s *events.PullState) { s.Mergeable = events.Conflicting }), false, false, gateGoes},
		"a draft":                   {with(func(s *events.PullState) { s.Draft = true }), false, false, gateGoes},
		"closed":                    {with(func(s *events.PullState) { s.State = events.StateClosed }), false, false, gateGoes},
		"another head":              {with(func(s *events.PullState) { s.Head = headB }), false, false, gateGoes},
	} {
		if got := judgeGate(c.state, headA, c.byTrain, c.may); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

// The run is that of the train that merges, and no other's.
func TestTheRunThatTestedATrain(t *testing.T) {
	t.Parallel()
	merging := func(change func(*trainData)) *trainData {
		d := &trainData{State: train.State{Train: &train.Train{Number: 3, Phase: train.PhaseMerging}}, Tested: headB, RunTrain: 3, RunURL: testedRun}
		change(d)
		return d
	}
	for name, c := range map[string]struct {
		d    *trainData
		want string
	}{
		"a green train that merges": {merging(func(*trainData) {}), testedRun},
		"no train":                  {merging(func(d *trainData) { d.State.Train = nil }), ""},
		"another train":             {merging(func(d *trainData) { d.State.Train.Number = 4 }), ""},
		"the run of another build":  {merging(func(d *trainData) { d.RunTrain = 2 }), ""},
		"no commit is tested":       {merging(func(d *trainData) { d.Tested = "" }), ""},
		"it is still tested":        {merging(func(d *trainData) { d.State.Train.Phase = train.PhaseTesting }), ""},
	} {
		if got := c.d.testedBy(train.Decision{Train: 3}); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestWhichHandoverStartsTheWholeGate(t *testing.T) {
	t.Parallel()
	hands := flow.Decision{Step: flow.StepHandover, Actions: []flow.Action{{Kind: flow.ActionHandover}}}
	for name, c := range map[string]struct {
		repo, state, from string
		d                 flow.Decision
		want              int
	}{
		"handed over":                     {repo, `{"pull":12}`, "review", hands, 12},
		"with the pull request it opened": {repo, `{"opened":{"pull":13}}`, "review", hands, 13},
		"without a pull request":          {repo, `{}`, "review", hands, 0},
		"without a state":                 {repo, ``, "review", hands, 0},
		"handed over once more":           {repo, `{"pull":12}`, flow.StepHandover, hands, 12},
		"it stays with the person":        {repo, `{"pull":12}`, flow.StepHandover, flow.Decision{Step: flow.StepHandover}, 0},
		"another step":                    {repo, `{"pull":12}`, "review", flow.Decision{Step: flow.StepMerged}, 0},
		"another repository":              {"o/r", `{"pull":12}`, "review", hands, 0},
	} {
		item := store.Item{Ref: store.ItemRef{Repo: c.repo, Number: 7}, State: json.RawMessage(c.state)}
		if got, err := pullToHandOver(item, c.from, c.d); err != nil || got != c.want {
			t.Errorf("%s: %d, %v; want %d", name, got, err, c.want)
		}
	}
	if _, err := pullToHandOver(store.Item{Ref: ref(7), State: json.RawMessage(`{`)}, "review", hands); err == nil {
		t.Error("a state that cannot be read is no error")
	}
}

func TestAPersonGetsTheWholeGate(t *testing.T) {
	t.Parallel()
	for step, want := range map[string][]int{events.GateLight: {12}, "": {12}, events.GateFull: nil} {
		r, host, _ := gateReactor(t, step)
		for range 2 { // a repeated write repeats nothing
			if err := r.labelForPerson(t.Context(), repo, 12); err != nil {
				t.Fatal(err)
			}
		}
		if got := host.FullGates(); !slices.Equal(got, want) {
			t.Errorf("%q: the whole gate runs on %v, want %v", step, got, want)
		}
	}
	closed := open(headA, "success")
	closed.State, closed.Gate = events.StateClosed, events.GateLight
	r, host, _ := gateReactor(t, events.GateLight)
	r.host = &stubHost{reads: []events.PullState{closed}}
	if err := r.labelForPerson(t.Context(), repo, 12); err != nil || len(host.FullGates()) != 0 {
		t.Errorf("a closed pull request: %v, %v", err, host.FullGates())
	}
	r.host = &stubHost{readErr: io.ErrUnexpectedEOF}
	if err := r.labelForPerson(t.Context(), repo, 12); err == nil {
		t.Error("a failed read is no error, so the write is not repeated")
	}
	if !timed(writeFullGate) {
		t.Error("a failed label is not set again by time")
	}
}

func TestTheRepositoryCheckNamesTheRightOfTheLightCheck(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "partition.yaml")
	if err := os.WriteFile(path, []byte("flows:\n  default: {flow: default, merge: train}\nroutes:\n  - policy: default\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	const name = "permission Commit statuses: write (light check)"
	list := func(f *repoFake, repo string) []RepositoryLine {
		return CheckRepository(t.Context(), RepositoryCheck{
			Settings: settings, Repo: config.Repo{Repo: repo, Base: "main", User: "alice"}, GitHub: f,
			Grant: func(context.Context, string, string) (bool, bool, error) { return true, true, nil },
		})
	}
	f := newRepoFake()
	if got := state(t, list(f, repo), name); got.State != CheckNo || got.Required || !strings.Contains(got.Reason, "whole gate") {
		t.Errorf("without the right: %+v", got)
	}
	f.installation.Permissions["statuses"] = "write"
	if got := state(t, list(f, repo), name); got.State != CheckYes {
		t.Errorf("with the right: %+v", got)
	}
	f.fail["installation"] = io.ErrUnexpectedEOF
	if got := state(t, list(f, repo), name); got.State != CheckUnknown {
		t.Errorf("not read: %+v", got)
	}
	if slices.ContainsFunc(list(newRepoFake(), "o/r"), func(l RepositoryLine) bool { return l.Name == name }) {
		t.Error("a repository without a light check is asked for the right")
	}
}

// CI gives a pull request the light check only when the train may merge it, so
// its rule names each protected path.
func TestTheRuleOfTheLightCheckNamesTheProtectedPaths(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "scripts", "changed-paths.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rules struct {
		Light struct {
			Gate []struct {
				Paths []string
				Tests bool
			}
		}
	}
	if err := json.Unmarshal(data, &rules); err != nil {
		t.Fatal(err)
	}
	named := func(p string) bool {
		for _, g := range rules.Light.Gate {
			for _, have := range g.Paths {
				base, anywhere := strings.CutPrefix(have, "**/")
				switch dir := strings.HasSuffix(have, "/"); {
				case have == p, have == p+"/", dir && strings.HasPrefix(p, have):
					return true
				case anywhere && !strings.Contains(base, "*") && filepath.Base(p) == base,
					anywhere && strings.HasPrefix(base, "*") && strings.HasSuffix(p, base[1:]):
					return true
				}
			}
		}
		return false
	}
	for _, p := range protectedPaths {
		if !named(p) {
			t.Errorf("scripts/changed-paths.json gives a change of %s the light check", p)
		}
	}
	for _, g := range rules.Light.Gate {
		if g.Tests != slices.Equal(g.Paths, neverMergedPaths) {
			t.Errorf("%q: tests %t, but never merged are %q", g.Paths, g.Tests, neverMergedPaths)
		}
	}
	if named("internal/flow/default.go") {
		t.Error("an open path is named")
	}
}

// A merge waits at most its limit, also over many reads.
func TestTheWaitForTheGateEnds(t *testing.T) {
	t.Parallel()
	r, _, _ := gateReactor(t, events.GateLight)
	clock := &fakeClock{now: start}
	r.now = clock.Now
	reads := 0
	for r.fullGate().wait("a") {
		reads++
		clock.Advance(fullGateRead)
	}
	if waited := clock.Now().Sub(start); waited != fullGateLimit || reads != int(fullGateLimit/fullGateRead) {
		t.Errorf("it waited %s with %d reads", waited, reads)
	}
	if clock.Advance(time.Minute); !r.fullGate().wait("a") || !r.fullGate().wait("b") {
		t.Error("another wait does not start anew")
	}
}
