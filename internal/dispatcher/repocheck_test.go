package dispatcher

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
)

// repoFake is what the list reads of GitHub and of the grants.
type repoFake struct {
	installation github.Installation
	labels       []string
	checks       int
	statuses     int
	files        map[string]string
	exists       bool
	granted      bool
	merge        github.MergeSettings
	// fail answers a read by its name with an error.
	fail map[string]error
	// trainCI answers TrainCI.
	trainCI bool
}

func newRepoFake() *repoFake {
	return &repoFake{
		installation: github.Installation{Permissions: map[string]string{
			"metadata": "read", "contents": "write", "issues": "write", "pull_requests": "write",
			"checks": "read", "statuses": "read", "actions": "write", "vulnerability_alerts": "read",
		}},
		labels: []string{"ready", "agent:handover", "partition:proposal"}, checks: 1,
		files:  map[string]string{"AGENTS.md": "The gate is `make verify`.\n"},
		exists: true, granted: true, fail: map[string]error{},
		merge: github.MergeSettings{DefaultBranch: "main", DeleteBranchOnMerge: new(bool)},
	}
}

func (f *repoFake) Installation(context.Context, string) (github.Installation, error) {
	return f.installation, f.fail["installation"]
}
func (f *repoFake) BranchHead(context.Context, string, string) (string, error) {
	return "abc", f.fail["base"]
}
func (f *repoFake) MergeSettings(context.Context, string) (github.MergeSettings, error) {
	return f.merge, f.fail["merge"]
}
func (f *repoFake) Labels(context.Context, string) ([]string, error) {
	return f.labels, f.fail["labels"]
}
func (f *repoFake) CheckRunCount(context.Context, string, string) (int, error) {
	return f.checks, f.fail["checks"]
}
func (f *repoFake) StatusCount(context.Context, string, string) (int, error) {
	return f.statuses, f.fail["statuses"]
}
func (f *repoFake) File(_ context.Context, _, path, _ string) ([]byte, error) {
	if err := f.fail[path]; err != nil {
		return nil, err
	}
	content, ok := f.files[path]
	if !ok {
		return nil, github.ErrNotFound
	}
	return []byte(content), nil
}

func (f *repoFake) list(repo config.Repo) []RepositoryLine {
	return CheckRepository(context.Background(), RepositoryCheck{
		Settings: &config.File{Repos: []config.Repo{repo}}, Repo: repo, GitHub: f,
		Grant: func(context.Context, string, string) (bool, bool, error) {
			return f.exists, f.granted, f.fail["grant"]
		},
	})
}

var checkedRepo = config.Repo{Repo: "o/r", Base: "main", User: "alice"}

const (
	lineInstalled = "the app is installed for the repository"
	lineBase      = "the base branch main exists"
	lineUser      = "the user of the repository exists and has the grant"
	lineContents  = "permission Contents: write (delivery)"
	lineChecks    = "the head of the base has a check run or commit status"
	lineFile      = "AGENTS.md is at the root of the base"
	lineGate      = "AGENTS.md names a gate"
	lineLabel     = "the accept label ready exists"
	lineAccepted  = "the accepted label partition:accepted exists"
	lineWritten   = "the labels partition writes exist"
)

// state returns the line of a name, and checks what a line that is not yes
// says.
func state(t *testing.T, lines []RepositoryLine, name string) RepositoryLine {
	t.Helper()
	i := slices.IndexFunc(lines, func(l RepositoryLine) bool { return l.Name == name })
	if i < 0 {
		t.Fatalf("no line %q in %+v", name, lines)
	}
	l := lines[i]
	if told := l.Reason != "" && l.Do != "" && strings.HasPrefix(l.Doc, docsURL); told == (l.State == CheckYes) {
		t.Errorf("%q: %+v", name, l)
	}
	return l
}

func TestTheRequiredLinesOfARepository(t *testing.T) {
	t.Parallel()
	broken := errors.New("github: HTTP 500")
	for name, c := range map[string]struct {
		change func(*repoFake)
		line   string
		want   string
	}{
		"installed":              {func(*repoFake) {}, lineInstalled, CheckYes},
		"not installed":          {func(f *repoFake) { f.fail["installation"] = github.ErrNotFound }, lineInstalled, CheckNo},
		"suspended":              {func(f *repoFake) { f.installation.Suspended = true }, lineInstalled, CheckNo},
		"installation not read":  {func(f *repoFake) { f.fail["installation"] = broken }, lineInstalled, CheckUnknown},
		"permission":             {func(*repoFake) {}, lineContents, CheckYes},
		"permission only read":   {func(f *repoFake) { f.installation.Permissions["contents"] = "read" }, lineContents, CheckNo},
		"permission missing":     {func(f *repoFake) { delete(f.installation.Permissions, "contents") }, lineContents, CheckNo},
		"permission unknown":     {func(f *repoFake) { f.fail["installation"] = broken }, lineContents, CheckUnknown},
		"permission without app": {func(f *repoFake) { f.fail["installation"] = github.ErrNotFound }, lineContents, CheckUnknown},
		"base":                   {func(*repoFake) {}, lineBase, CheckYes},
		"no base":                {func(f *repoFake) { f.fail["base"] = github.ErrNotFound }, lineBase, CheckNo},
		"base not read":          {func(f *repoFake) { f.fail["base"] = broken }, lineBase, CheckUnknown},
		"base without contents":  {func(f *repoFake) { delete(f.installation.Permissions, "contents") }, lineBase, CheckUnknown},
		"user":                   {func(*repoFake) {}, lineUser, CheckYes},
		"no user":                {func(f *repoFake) { f.exists = false }, lineUser, CheckNo},
		"no grant":               {func(f *repoFake) { f.granted = false }, lineUser, CheckNo},
		"grant not read":         {func(f *repoFake) { f.fail["grant"] = broken }, lineUser, CheckUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRepoFake()
			c.change(f)
			l := state(t, f.list(checkedRepo), c.line)
			if l.State != c.want || !l.Required {
				t.Errorf("%+v, want %s and required", l, c.want)
			}
		})
	}
}

func TestARepositoryWithoutAUserInTheStore(t *testing.T) {
	t.Parallel()
	l := state(t, newRepoFake().list(config.Repo{Repo: "o/r", Base: "main"}), lineUser)
	if l.State != CheckNo {
		t.Errorf("%+v", l)
	}
}

func TestAMissingPermissionIsNamedWithItsFeature(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		repo       config.Repo
		permission string
		line       string
	}{
		{config.Repo{FlakyIssues: true}, "issues", "permission Issues: write (delivery, flaky issues)"},
		{config.Repo{DependencyIssues: true}, "vulnerability_alerts", "permission Dependabot alerts: read (dependency issues)"},
		{config.Repo{Release: &config.ReleaseSpec{CandidateWorkflow: "c.yml"}}, "actions", "permission Actions: write (the candidate workflow of releases)"},
		{config.Repo{Release: &config.ReleaseSpec{ReleaseWorkflow: "r.yml"}}, "actions", "permission Actions: read (the release workflow of releases)"},
	} {
		f := newRepoFake()
		delete(f.installation.Permissions, c.permission)
		c.repo.Repo, c.repo.Base, c.repo.User = "o/r", "main", "alice"
		if l := state(t, f.list(c.repo), c.line); l.State != CheckNo || !strings.Contains(l.Reason, "needed by") {
			t.Errorf("%+v", l)
		}
	}
	// A feature that is off needs nothing.
	for _, l := range newRepoFake().list(checkedRepo) {
		if strings.Contains(l.Name, "Actions") || strings.Contains(l.Name, "Dependabot") || strings.HasPrefix(l.Name, "the workflow") {
			t.Errorf("unexpected line %+v", l)
		}
	}
}

const goodCandidate = `name: candidate
run-name: candidate ${{ inputs.request || 'check' }}
on:
  workflow_dispatch:
    inputs:
      commit: {required: true, type: string}
      request: {required: true, type: string}
`

func releasing() config.Repo {
	r := checkedRepo
	r.Release = &config.ReleaseSpec{CandidateWorkflow: "c.yml", ReleaseWorkflow: "r.yml"}
	return r
}

func TestTheWorkflowsOfAReleaseSection(t *testing.T) {
	t.Parallel()
	const (
		candidateExists = "the workflow c.yml exists on the default branch"
		releaseExists   = "the workflow r.yml exists on the default branch"
		takes           = "the workflow c.yml takes what partition sends"
	)
	fake := func() *repoFake {
		f := newRepoFake()
		f.files[".github/workflows/c.yml"] = goodCandidate
		f.files[".github/workflows/r.yml"] = "on: push\n"
		return f
	}
	lines := fake().list(releasing())
	for _, name := range []string{candidateExists, releaseExists, takes} {
		if l := state(t, lines, name); l.State != CheckYes || !l.Required {
			t.Errorf("%+v", l)
		}
	}
	f := fake()
	delete(f.files, ".github/workflows/c.yml")
	delete(f.files, ".github/workflows/r.yml")
	lines = f.list(releasing())
	for name, want := range map[string]string{candidateExists: CheckNo, releaseExists: CheckNo, takes: CheckUnknown} {
		if l := state(t, lines, name); l.State != want {
			t.Errorf("%+v, want %s", l, want)
		}
	}
	f = fake()
	f.fail[".github/workflows/c.yml"] = errors.New("github: HTTP 502")
	lines = f.list(releasing())
	for name, want := range map[string]string{candidateExists: CheckUnknown, releaseExists: CheckYes, takes: CheckUnknown} {
		if l := state(t, lines, name); l.State != want {
			t.Errorf("%+v, want %s", l, want)
		}
	}
	// A file that is read and breaks the contract.
	f = fake()
	f.files[".github/workflows/c.yml"] = strings.Replace(goodCandidate, "      commit: {required: true, type: string}\n", "", 1)
	l := state(t, f.list(releasing()), takes)
	if l.State != CheckNo || !l.Required || !strings.Contains(l.Reason, "no input commit") {
		t.Errorf("%+v, want no and the missing input", l)
	}
}

func TestWhatTheCandidateWorkflowTakes(t *testing.T) {
	t.Parallel()
	replace := func(old, new string) string { return strings.Replace(goodCandidate, old, new, 1) }
	for name, c := range map[string]struct {
		file string
		want string
	}{
		"good":                  {goodCandidate, ""},
		"index form":            {replace("inputs.request || 'check'", "github.event.inputs['request']"), ""},
		"format placeholder":    {replace("inputs.request || 'check'", "format('candidate {0}', inputs.request)"), ""},
		"other case":            {replace("inputs.request", "INPUTS.request"), ""},
		"after the expression":  {replace("inputs.request || 'check' }}", "github.sha }} inputs.request"), "run-name"},
		"optional extra input":  {goodCandidate + "      more: {type: string}\n", ""},
		"extra with default":    {goodCandidate + "      more: {required: true, default: x}\n", ""},
		"required extra input":  {goodCandidate + "      more: {required: true}\n", "requires the input more"},
		"no commit":             {replace("      commit: {required: true, type: string}\n", ""), "no input commit"},
		"no request":            {replace("      request: {required: true, type: string}\n", ""), "no input request"},
		"no run-name":           {replace("run-name: candidate ${{ inputs.request || 'check' }}\n", ""), "run-name"},
		"the word only":         {replace("${{ inputs.request || 'check' }}", "on request"), "run-name"},
		"another input":         {replace("inputs.request ||", "inputs.requester ||"), "run-name"},
		"a list of triggers":    {"run-name: ${{ inputs.request }}\non: [push, workflow_dispatch]\n", "no input commit"},
		"one trigger":           {"run-name: ${{ inputs.request }}\non: push\n", "no trigger workflow_dispatch"},
		"dispatch without keys": {"run-name: ${{ inputs.request }}\non:\n  workflow_dispatch:\n", "no input commit"},
		"not yaml":              {"on: [", "not a readable workflow"},
		"empty":                 {"", "no trigger workflow_dispatch"},
	} {
		got := strings.Join(candidateProblems([]byte(c.file)), "; ")
		if (c.want == "" && got != "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	// The workflow of partition itself keeps the contract.
	own, err := os.ReadFile("../../.github/workflows/candidate.yml")
	if err != nil {
		t.Fatal(err)
	}
	if got := candidateProblems(own); len(got) != 0 {
		t.Errorf("candidate.yml: %v", got)
	}
}

func TestTheAdviceOfARepository(t *testing.T) {
	t.Parallel()
	broken := errors.New("github: HTTP 500")
	for name, c := range map[string]struct {
		change func(*repoFake)
		line   string
		want   string
	}{
		"accept label":             {func(*repoFake) {}, lineLabel, CheckYes},
		"accept label, other case": {func(f *repoFake) { f.labels = []string{"Ready"} }, lineLabel, CheckYes},
		"no accept label":          {func(f *repoFake) { f.labels = nil }, lineLabel, CheckNo},
		"labels not read":          {func(f *repoFake) { f.fail["labels"] = broken }, lineLabel, CheckUnknown},
		"written labels":           {func(*repoFake) {}, lineWritten, CheckYes},
		"no written label":         {func(f *repoFake) { f.labels = []string{"ready"} }, lineWritten, CheckNo},
		"written not read":         {func(f *repoFake) { f.fail["labels"] = broken }, lineWritten, CheckUnknown},
		"a check run":              {func(*repoFake) {}, lineChecks, CheckYes},
		"a status":                 {func(f *repoFake) { f.checks, f.statuses = 0, 1 }, lineChecks, CheckYes},
		"a status, runs not read":  {func(f *repoFake) { f.fail["checks"], f.statuses = broken, 1 }, lineChecks, CheckYes},
		"a run without statuses":   {func(f *repoFake) { delete(f.installation.Permissions, "statuses") }, lineChecks, CheckYes},
		"no check":                 {func(f *repoFake) { f.checks = 0 }, lineChecks, CheckNo},
		"runs not read":            {func(f *repoFake) { f.fail["checks"], f.checks = broken, 0 }, lineChecks, CheckUnknown},
		"checks without base":      {func(f *repoFake) { f.fail["base"] = github.ErrNotFound }, lineChecks, CheckUnknown},
		"AGENTS.md":                {func(*repoFake) {}, lineFile, CheckYes},
		"no AGENTS.md":             {func(f *repoFake) { delete(f.files, "AGENTS.md") }, lineFile, CheckNo},
		"AGENTS.md not read":       {func(f *repoFake) { f.fail["AGENTS.md"] = broken }, lineFile, CheckUnknown},
		"a gate":                   {func(*repoFake) {}, lineGate, CheckYes},
		"no gate":                  {func(f *repoFake) { f.files["AGENTS.md"] = "Run `make`.\nThe gate runs.\n" }, lineGate, CheckUnknown},
		"gate without AGENTS.md":   {func(f *repoFake) { delete(f.files, "AGENTS.md") }, lineGate, CheckUnknown},
		"gate not read":            {func(f *repoFake) { f.fail["AGENTS.md"] = broken }, lineGate, CheckUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRepoFake()
			c.change(f)
			l := state(t, f.list(checkedRepo), c.line)
			if l.State != c.want || l.Required {
				t.Errorf("%+v, want %s as advice", l, c.want)
			}
		})
	}
}

func TestTheLabelsPartitionWritesFollowTheFeatures(t *testing.T) {
	t.Parallel()
	repo := checkedRepo
	repo.Proposals, repo.RefineIssues, repo.FlakyIssues, repo.DependencyIssues, repo.RefineProposals = true, true, true, true, true
	f := newRepoFake()
	f.labels = []string{"ready", "agent:handover"}
	l := state(t, f.list(repo), lineWritten)
	want := "missing: partition:proposal, partition:refinement, bug, dependencies, partition:refine, pbi"
	if l.Reason != want {
		t.Errorf("%q, want %q", l.Reason, want)
	}
	// Learn tasks write proposals with Proposals off too.
	off := repo
	off.Proposals = false
	if l := state(t, f.list(off), lineWritten); !strings.Contains(l.Reason, "partition:proposal") || strings.Contains(l.Reason, "pbi") {
		t.Errorf("%+v", l)
	}
	// The old name of a label counts while the changeover has not ended.
	f.labels = []string{"agent:handover", "agent:proposal", "partition:refinement", "bug", "dependencies", "partition:refine", "pbi"}
	if l := state(t, f.list(repo), lineWritten); l.State != CheckYes {
		t.Errorf("%+v", l)
	}
	repo.OldLabelsEnded = true
	if l := state(t, f.list(repo), lineWritten); l.Reason != "missing: partition:proposal" {
		t.Errorf("%+v", l)
	}
}

func TestTheBreakdownLabelIsNamedWhileItIsMissing(t *testing.T) {
	t.Parallel()
	repo := checkedRepo
	f := newRepoFake()
	const line = "the breakdown label partition:breakdown exists"
	if slices.ContainsFunc(f.list(repo), func(l RepositoryLine) bool { return l.Name == line }) {
		t.Error("named with the setting off")
	}
	repo.BreakdownIssues = true
	if l := state(t, f.list(repo), line); l.State != CheckNo || l.Required || l.Do != "create the label partition:breakdown" {
		t.Errorf("%+v", l)
	}
	f.labels = []string{"Partition:Breakdown"}
	if l := state(t, f.list(repo), line); l.State != CheckYes {
		t.Errorf("%+v", l)
	}
}

func TestTheAdviceAboutABaseThatAMergeDeletes(t *testing.T) {
	t.Parallel()
	on, off := true, false
	for name, c := range map[string]struct {
		base   string
		change func(*repoFake)
		want   string
	}{
		"deletes, another base":       {"release/next", func(f *repoFake) { f.merge.DeleteBranchOnMerge = &on }, CheckNo},
		"keeps, another base":         {"release/next", func(f *repoFake) { f.merge.DeleteBranchOnMerge = &off }, CheckYes},
		"deletes, the default branch": {"main", func(f *repoFake) { f.merge.DeleteBranchOnMerge = &on }, CheckYes},
		"not named, default branch":   {"main", func(f *repoFake) { f.merge.DeleteBranchOnMerge = nil }, CheckYes},
		"not named, another base":     {"release/next", func(f *repoFake) { f.merge.DeleteBranchOnMerge = nil }, CheckUnknown},
		"no default branch named": {"release/next", func(f *repoFake) {
			f.merge = github.MergeSettings{DeleteBranchOnMerge: &on}
		}, CheckUnknown},
		"not read":      {"release/next", func(f *repoFake) { f.fail["merge"] = errors.New("github: HTTP 500") }, CheckUnknown},
		"not installed": {"release/next", func(f *repoFake) { f.fail["installation"] = github.ErrNotFound }, CheckUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRepoFake()
			c.change(f)
			repo := checkedRepo
			repo.Base = c.base
			l := state(t, f.list(repo), "the base branch "+c.base+" is not deleted on merge")
			if l.State != c.want || l.Required {
				t.Errorf("%+v, want %s as advice", l, c.want)
			}
		})
	}
}

func TestNamesGate(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"| `scripts/verify.sh` | the gate |": true,
		"Gate: `make`":                       true,
		"the gates `a`":                      false,
		"run `make gate`":                    true,
		"run `gated`":                        false,
		"the gate\n`make`":                   false,
		"the gate runs":                      false,
	} {
		if got := namesGate([]byte(text)); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

const lineConfig = ".agents/config.json has the gate AGENTS.md names"

func TestTheGateOfTheSettingsFile(t *testing.T) {
	t.Parallel()
	broken := errors.New("github: HTTP 500")
	config := func(content string) func(*repoFake) {
		return func(f *repoFake) { f.files[".agents/config.json"] = content }
	}
	both := func(content, agents string) func(*repoFake) {
		return func(f *repoFake) { config(content)(f); f.files["AGENTS.md"] = agents }
	}
	const same = `{"gate": "make verify"}`
	for name, c := range map[string]struct {
		change func(*repoFake)
		want   string
		// reason and do are parts of what the line says.
		reason, do string
	}{
		"the same":                   {config(same), CheckYes, "", ""},
		"other keys":                 {config(`{"x": 1, "gate": " make verify "}`), CheckYes, "", ""},
		"false":                      {config(`{"gate": false}`), CheckYes, "", ""},
		"false, no file":             {func(f *repoFake) { config(`{"gate": false}`)(f); delete(f.files, "AGENTS.md") }, CheckYes, "", ""},
		"second span of a gate line": {both(same, "Gate: `a` or `make verify`.\n"), CheckYes, "", ""},
		"second gate line":           {both(same, "Gate: `a`.\nThe gate is `make verify`.\n"), CheckYes, "", ""},
		"a pipe in a table":          {both(`{"gate": "a | b"}`, "| `a \\| b` | the gate |\n"), CheckYes, "", ""},
		"no key":                     {config(`{}`), CheckNo, "has no gate", "add the key gate"},
		"null":                       {config(`{"gate": null}`), CheckNo, "has no gate", "add the key gate"},
		"an empty command":           {config(`{"gate": " "}`), CheckNo, "has no gate", "add the key gate"},
		"another command":            {config(`{"gate": "make test"}`), CheckNo, `names "make test"`, "the same command"},
		"named beside the gate":      {both(same, "Run `make verify`.\nThe gate is `make`.\n"), CheckNo, `names "make verify"`, "the same command"},
		"AGENTS.md without a gate":   {both(same, "Nothing.\n"), CheckNo, "names no gate", "the same command"},
		"no AGENTS.md":               {func(f *repoFake) { config(same)(f); delete(f.files, "AGENTS.md") }, CheckNo, "names no gate", "the same command"},
		"AGENTS.md not read": {func(f *repoFake) { config(same)(f); f.fail["AGENTS.md"] = broken }, CheckUnknown,
			"AGENTS.md was not read: github: HTTP 500", "readable"},
		"not read":       {func(f *repoFake) { f.fail[".agents/config.json"] = broken }, CheckUnknown, "HTTP 500", "again"},
		"base not read":  {func(f *repoFake) { f.fail["base"] = broken }, CheckUnknown, "HTTP 500", "base readable"},
		"not JSON":       {config(`{"gate": `), CheckUnknown, "not parsed", "JSON object"},
		"empty":          {config(``), CheckUnknown, "not parsed", "JSON object"},
		"not an object":  {config(`["make"]`), CheckUnknown, "not parsed", "JSON object"},
		"null file":      {config(`null`), CheckUnknown, "not a JSON object", "JSON object"},
		"true":           {config(`{"gate": true}`), CheckUnknown, "neither a command nor false", "JSON object"},
		"a list of them": {config(`{"gate": ["make verify"]}`), CheckUnknown, "neither a command nor false", "JSON object"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRepoFake()
			c.change(f)
			l := state(t, f.list(checkedRepo), lineConfig)
			if l.State != c.want || l.Required || !strings.Contains(l.Reason, c.reason) || !strings.Contains(l.Do, c.do) {
				t.Errorf("%+v, want %s as advice, %q, %q", l, c.want, c.reason, c.do)
			}
		})
	}
}

func TestARepositoryWithoutASettingsFileHasNoLineOfIt(t *testing.T) {
	t.Parallel()
	for _, l := range newRepoFake().list(checkedRepo) {
		if l.Name == lineConfig {
			t.Errorf("unexpected line %+v", l)
		}
	}
}

func (f *repoFake) TrainCI(context.Context, string, string) (bool, error) {
	return f.trainCI, f.fail["train"]
}

func TestTheCheckSaysWhenCIDoesNotRunForTrains(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "partition.yaml")
	if err := os.WriteFile(path, []byte("flows:\n  default: {flow: default, merge: train}\nroutes:\n  - policy: default\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	const name = "CI runs on a push to partition/train/**"
	for runs, want := range map[bool]string{false: CheckNo, true: CheckYes} {
		f := newRepoFake()
		f.trainCI = runs
		lines := CheckRepository(context.Background(), RepositoryCheck{
			Settings: settings, Repo: checkedRepo, GitHub: f,
			Grant: func(context.Context, string, string) (bool, bool, error) { return true, true, nil },
		})
		if got := state(t, lines, name); got.State != want || !got.Required {
			t.Errorf("CI %v: %+v", runs, got)
		}
		state(t, lines, "permission Actions: write (merge train)")
	}
	if slices.ContainsFunc(newRepoFake().list(checkedRepo), func(l RepositoryLine) bool { return l.Name == name }) {
		t.Error("a repository without a train is checked for its CI")
	}
}

func TestTheAcceptedLabelIsNamedWhileItIsMissing(t *testing.T) {
	t.Parallel()
	repo := checkedRepo
	f := newRepoFake()
	const line = lineAccepted
	if l := state(t, f.list(repo), line); l.State != CheckNo || l.Required || l.Do != "create the label partition:accepted" {
		t.Errorf("%+v", l)
	}
	f.labels = []string{"Partition:Accepted"}
	if l := state(t, f.list(repo), line); l.State != CheckYes {
		t.Errorf("%+v", l)
	}
	repo.AcceptByLabel = new(false)
	if slices.ContainsFunc(f.list(repo), func(l RepositoryLine) bool { return l.Name == line }) {
		t.Error("named with the switch off")
	}
}
