package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func TestTheTouchesLineCoversProtectedPaths(t *testing.T) {
	cases := []struct {
		name    string
		files   []string
		touches []string
		refused []string
	}{
		{"no line", []string{"internal/flow/a.go"}, nil, []string{"internal/flow/a.go"}},
		{"the file", []string{"go.mod"}, []string{"go.mod"}, nil},
		{"a directory", []string{"internal/flow/a.go", "internal/flow/p/x.md"}, []string{"internal/flow/"}, nil},
		{"a directory without slash", []string{"internal/flow/a.go"}, []string{"internal/flow"}, nil},
		{"a name that only starts like it", []string{"internal/flowers/a.go"}, []string{"internal/flow"}, []string{"internal/flowers/a.go"}},
		{"one of two", []string{"internal/flow/a.go", "internal/store/a.go"}, []string{"internal/flow/"}, []string{"internal/store/a.go"}},
		{"the repository as a whole", []string{"go.mod"}, []string{".", "/"}, []string{"go.mod"}},
		{"open paths", []string{"docs/flow.md", "site/src/content/a.mdx"}, nil, nil},
		{"a test below docs/", []string{"docs/a_test.go"}, nil, []string{"docs/a_test.go"}},
		{"workflow files", []string{".github/workflows/ci.yml"}, []string{".github/"}, []string{".github/workflows/ci.yml"}},
		{"the list", []string{"internal/dispatcher/protected.go"}, []string{"internal/dispatcher/protected.go"}, []string{"internal/dispatcher/protected.go"}},
		{"the ADRs", []string{"docs/adr/0009-x.md"}, []string{"docs/"}, []string{"docs/adr/0009-x.md"}},
		{"the gate", []string{"scripts/verify.sh", "scripts/demo.sh"}, []string{"scripts/"}, []string{"scripts/verify.sh"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			why := protectedChanges(12, c.files, c.touches)
			if (why == "") != (len(c.refused) == 0) {
				t.Fatalf("reason %q, want %q refused", why, c.refused)
			}
			for _, f := range c.files {
				if named := strings.Contains(why, events.Code(f)); named != slices.Contains(c.refused, f) {
					t.Errorf("%s named: %v, in %q", f, named, why)
				}
			}
		})
	}
}

func TestAReasonNamesTheFirstProtectedPaths(t *testing.T) {
	var files []string
	for i := range maxProtectedNamed + 2 {
		files = append(files, fmt.Sprintf("internal/%02d.go", i))
	}
	why := protectedChanges(12, append(files, files[0]), nil)
	if !strings.Contains(why, events.Code(files[maxProtectedNamed-1])+" and 2 more;") || strings.Contains(why, files[maxProtectedNamed]) {
		t.Errorf("reason %q", why)
	}
}

// approveChanging brings item 7, whose issue names the paths, to the approval
// of a pull request with these files and green checks.
func (e *reactEnv) approveChanging(touches []string, files ...string) {
	e.t.Helper()
	if err := e.tracker.AcceptTouching(e.ctx, ref(7), touches...); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	implement := e.take()
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		e.t.Fatal(err)
	}
	if err := e.host.SetFiles(repo, 12, files...); err != nil {
		e.t.Fatal(err)
	}
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	review := e.take()
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
}

func TestAProtectedPathTheAcceptedTextDoesNotNameIsLeftToAPerson(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{CloseIssues: func(string) bool { return true }})
	e.approveChanging([]string{"internal/flow/"}, "internal/flow/a.go", "internal/store/a.go", "docs/flow.md")
	want := "the merge was refused: protected_path: " + protectedChanges(12, []string{"internal/store/a.go"}, nil)
	if got := e.handovers(); e.step() != flow.StepHandover || len(e.host.Merges()) != 0 || !slices.Equal(got, []string{want}) {
		t.Fatalf("step %s, merges %+v, handovers %q", e.step(), e.host.Merges(), got)
	}
	e.none()
	// The merge of a person closes the issue, as that for workflow files does.
	e.mergeByHand()
	if e.step() != flow.StepMerged || !slices.Equal(e.closes(), []string{ref(7).String() + " #12"}) {
		t.Errorf("after the merge: step %s, closes %q", e.step(), e.closes())
	}
}

func TestAProtectedPathTheAcceptedTextNamesIsMerged(t *testing.T) {
	e := newReactEnv(t, ReactorOptions{})
	e.approveChanging([]string{"internal/flow/", "go.mod"}, "internal/flow/a.go", "go.mod", "docs/flow.md")
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Errorf("step %s, merges %+v, handovers %q", e.step(), e.host.Merges(), e.handovers())
	}
}

// Items in flight end on their version, which does not know the rule.
func TestAnItemOfAnEarlierVersionIsMergedAsBefore(t *testing.T) {
	only, err := flow.NewRegistry(flow.DefaultV11{})
	if err != nil {
		t.Fatal(err)
	}
	e := newReactEnv(t, ReactorOptions{Flows: only})
	e.approveChanging(nil, "internal/store/a.go")
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}

func TestTheRuleHoldsForThisRepositoryAndMergesNothingItCannotRead(t *testing.T) {
	guarded := approvedA
	guarded.Protected = &flow.ProtectedMerge{Touches: []string{"internal/flow/"}}
	cut := "pull request #12 changes 3001 files"
	cases := []struct {
		name        string
		host        stubHost
		repo        string
		typ, reason string
	}{
		{"a protected path", stubHost{files: []string{"go.mod"}}, repo, flow.EventMergeRefused, flow.RefusedProtectedPath},
		{"the name in other case", stubHost{files: []string{"go.mod"}}, strings.ToLower(repo), flow.EventMergeRefused, flow.RefusedProtectedPath},
		{"another repository", stubHost{files: []string{"go.mod"}}, "GravionLabs/sandbox", flow.EventMergeDone, ""},
		{"an unreadable list", stubHost{filesErr: errors.New("HTTP 502")}, repo, flow.EventMergeFailed, ""},
		{"a cut-off list", stubHost{filesCut: cut}, repo, flow.EventMergeRefused, flow.RefusedProtectedPath},
		{"nothing protected", stubHost{files: []string{"internal/flow/a.go"}}, repo, flow.EventMergeDone, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			host := c.host
			host.reads = []events.PullState{open(headA, "success")}
			typ, o := (&Reactor{host: &host}).merge(context.Background(), store.ItemRef{Repo: c.repo, Number: 7}, guarded)
			if typ != c.typ || o.Reason != c.reason || (typ == flow.EventMergeDone) != (len(host.merged) == 1) {
				t.Errorf("merge = %s %+v, merged %q", typ, o, host.merged)
			}
		})
	}
}
