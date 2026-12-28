package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// withLabels adds the lines to the github section and the keys to the entry of
// GravionLabs/other of validFile.
func withLabels(github, repo string) string {
	content := strings.Replace(validFile, "  reconcile: 1m\n", "  reconcile: 1m\n"+github, 1)
	return strings.Replace(content, "user: second}", "user: second"+repo+"}", 1)
}

func TestLabels(t *testing.T) {
	skip := []string{"interactive", "needs-decision", "needs-refinement"}
	instance := "  accept_label: agent:auto\n  skip_labels: [later]\n"
	for name, c := range map[string]struct {
		github, repo, ask string
		accept            string
		skip              []string
	}{
		"defaults":          {accept: "ready", skip: skip},
		"instance":          {github: instance, accept: "partition:auto", skip: []string{"later"}},
		"repo overrides":    {github: instance, repo: ", accept_label: ready, skip_labels: [hold]", accept: "ready", skip: []string{"hold"}},
		"repo without case": {repo: ", accept_label: go", ask: "gravionlabs/OTHER", accept: "go", skip: skip},
		"no skip labels":    {repo: ", skip_labels: []", accept: "ready"},
	} {
		t.Run(name, func(t *testing.T) {
			f, err := LoadMoved(writeFile(t, withLabels(c.github, c.repo)), flow.Builtin())
			if err != nil {
				t.Fatal(err)
			}
			if c.ask == "" {
				c.ask = "GravionLabs/other"
			}
			if got := f.Labels(c.ask); got.Accept != c.accept || !slices.Equal(got.Skip, c.skip) {
				t.Errorf("labels %+v, want %q and %q", got, c.accept, c.skip)
			}
		})
	}
}

func TestRefusedLabels(t *testing.T) {
	for name, c := range map[string]struct{ github, repo, want string }{
		"empty instance label": {github: "  accept_label: \"\"\n", want: "github.accept_label: is empty"},
		"blank repo label":     {repo: `, accept_label: " "`, want: "repos[1].accept_label: is empty"},
		"accept is a default skip label": {github: "  accept_label: Interactive\n",
			want: `repos[0]: the accept label "Interactive" is also a skip label`},
		"accept is a repo skip label": {repo: ", skip_labels: [READY]",
			want: `repos[1]: the accept label "ready" is also a skip label`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := LoadMoved(writeFile(t, withLabels(c.github, c.repo)), flow.Builtin())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %v, want %q", err, c.want)
			}
		})
	}
}

func TestCloseIssuesIsOffUnlessTheRepositorySetsIt(t *testing.T) {
	f, err := LoadMoved(writeFile(t, withLabels("", ", close_issues: true")), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	for repo, want := range map[string]bool{"gravionlabs/OTHER": true, "GravionLabs/delivery-sandbox": false, "a/b": false} {
		if got := f.CloseIssues(repo); got != want {
			t.Errorf("CloseIssues(%s) = %v", repo, got)
		}
	}
	if _, err := LoadMoved(writeFile(t, withLabels("", ", close_issues: sometimes")), flow.Builtin()); err == nil {
		t.Error("a value that is no boolean is accepted")
	}
}

func TestFlakyIssuesAreOffByDefault(t *testing.T) {
	f, err := LoadMoved(writeFile(t, withLabels("", ", flaky_issues: true")), flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range f.Repositories() {
		if got, want := f.FlakyIssues(r), r == "GravionLabs/other"; got != want {
			t.Errorf("FlakyIssues(%s) = %v", r, got)
		}
	}
	if f.FlakyIssues("GravionLabs/unlisted") {
		t.Error("a repository that is not listed has flaky issues")
	}
}

// Criteria 1, 4 and 5: a renamed label counts under both names until the
// changeover of the repository ends; any other label has one name.
func TestTheNamesOfTheLabels(t *testing.T) {
	for label, want := range map[string][]string{
		"agent:auto":     {"partition:auto", "agent:auto"},
		"Partition:Auto": {"partition:auto", "agent:auto"},
		"agent:plan":     {"partition:plan", "agent:plan"},
		"partition:plan": {"partition:plan", "agent:plan"},
		"agent:proposal": {"partition:proposal", "agent:proposal"},
		"ready":          {"ready"},
		"agent:handover": {"agent:handover"},
	} {
		if got := LabelNames(label, false); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", label, got, want)
		}
		if got := LabelNames(label, true); !slices.Equal(got, want[:1]) {
			t.Errorf("%s, ended: %v, want %v", label, got, want[:1])
		}
	}
}

func TestTheChangeoverOfARepositoryEnds(t *testing.T) {
	accept, ready := "agent:auto", "ready"
	repo := func(name string, ended bool, label *string) Repo {
		return Repo{Repo: name, Base: "main", User: "u", AcceptLabel: label, PlanIssues: true, OldLabelsEnded: ended}
	}
	repos := []Repo{repo("o/on", false, &accept), repo("o/done", true, &accept), repo("o/other", false, &ready)}
	f, err := new(File).WithStored(Stored{Repos: repos})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]struct{ accept, plan, proposal []string }{
		"o/on":   {[]string{"partition:auto", "agent:auto"}, []string{"partition:plan", "agent:plan"}, []string{"partition:proposal", "agent:proposal"}},
		"O/Done": {[]string{"partition:auto"}, []string{"partition:plan"}, []string{"partition:proposal"}},
		// Another value has no second name.
		"o/other": {[]string{"ready"}, []string{"partition:plan", "agent:plan"}, []string{"partition:proposal", "agent:proposal"}},
	} {
		if got := f.Labels(name).Accepts(); !slices.Equal(got, want.accept) {
			t.Errorf("%s: accept %v, want %v", name, got, want.accept)
		}
		if got := f.PlanLabels(name); !slices.Equal(got, want.plan) {
			t.Errorf("%s: plan %v, want %v", name, got, want.plan)
		}
		if got := f.ProposalLabels(name); !slices.Equal(got, want.proposal) {
			t.Errorf("%s: proposal %v, want %v", name, got, want.proposal)
		}
	}
	// A route by a label matches it under the names in force.
	f.Routes = []Route{{Label: "partition:auto", Policy: "p"}}
	f.policies = map[string]resolved{"p": {flow: "default"}}
	for _, test := range []struct {
		repo, label string
		want        bool
	}{{"o/on", "Agent:Auto", true}, {"o/done", "agent:auto", false}, {"o/done", "partition:auto", true}} {
		if _, _, _, err := f.Route(test.repo, []string{test.label}); (err == nil) != test.want {
			t.Errorf("%s %s: %v", test.repo, test.label, err)
		}
	}
}

func TestASkipLabelCountsUnderBothNames(t *testing.T) {
	f, err := new(File).WithStored(Stored{Repos: []Repo{{Repo: "o/r", Base: "main", User: "u", SkipLabels: []string{"agent:plan", "later"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Labels("o/r").Skip; !slices.Equal(got, []string{"partition:plan", "agent:plan", "later"}) {
		t.Errorf("%v", got)
	}
}
