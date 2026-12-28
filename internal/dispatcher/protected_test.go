package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func TestTheTouchesLineCoversProtectedPaths(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		files   []string
		touches []string
		refused []string
	}{
		{"no line", []string{"deploy/a.yaml"}, nil, []string{"deploy/a.yaml"}},
		{"the file", []string{"go.mod"}, []string{"go.mod"}, nil},
		{"a directory", []string{"deploy/a.yaml", "deploy/keycloak/b.sh"}, []string{"deploy/"}, nil},
		{"a directory without slash", []string{"deploy/a.yaml"}, []string{"deploy"}, nil},
		{"a name that only starts like it", []string{"deploy/a.yaml"}, []string{"dep", "deploy/a"}, []string{"deploy/a.yaml"}},
		{"one of two", []string{"deploy/a.yaml", "internal/update/a.go"}, []string{"deploy/"}, []string{"internal/update/a.go"}},
		{"the repository as a whole", []string{"go.mod"}, []string{".", "/"}, []string{"go.mod"}},
		{"open paths", []string{"docs/flow.md", "internal/flow/default.go", "scripts/changed-paths.json", "scripts/filesize/filesize_test.go",
			"web/src/main.ts", "schema/protocol/a.json", "new/a.go"}, nil, nil},
		{"a protected file beside open ones", []string{"internal/dispatcher/merge.go", "internal/dispatcher/mergeorder.go"}, nil, []string{"internal/dispatcher/merge.go"}},
		{"a test in a protected folder", []string{"internal/webauth/webauth_test.go", "web/src/app/auth/session.spec.ts", "deploy/demo_test.go"}, nil, nil},
		{"workflow files", []string{".github/workflows/ci.yml", ".github/zizmor.yml"}, []string{".github/"}, []string{".github/workflows/ci.yml"}},
		{"the list", []string{"internal/dispatcher/protected.go"}, []string{"internal/dispatcher/protected.go"}, []string{"internal/dispatcher/protected.go"}},
		{"the ADRs", []string{"docs/adr/0009-x.md"}, []string{"docs/"}, []string{"docs/adr/0009-x.md"}},
		{"the gate", []string{"scripts/verify.sh", "scripts/select/main.go"}, []string{"scripts/"}, []string{"scripts/verify.sh"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			why := protectedChanges(12, protectedFiles(c.files, nil, c.touches, true, nil), true)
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

// The paths no session changes without a person, and the folders that hold one,
// which a proposal warns of.
func TestProtectedPaths(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]struct{ protected, holds bool }{
		"docs/flow.md": {}, "docs/research-log/": {}, "internal/flow/default.go": {}, "web/src/app/item/": {},
		"web/src/app/authors.ts": {}, "internal/worker/worker.go": {}, "GLOSSARY.md": {}, "docs/AGENTS.md": {},
		"docs/adr/0009.md": {true, true}, "docs/adr/": {true, true}, "AGENTS.md": {true, true}, ".claude/settings.json": {true, true},
		"docs/../scripts/verify.sh": {true, true}, "web/src/app/item/../auth/session.ts": {true, true},
		// Foreign code in a new folder too.
		"new/go.mod": {true, true}, "new/package.json": {true, true}, "new/package-lock.json": {true, true},
		// A test is open, but not where the dispatcher never merges.
		"internal/update/update_test.go": {}, "web/src/app/auth/oidc-session.spec.ts": {},
		"templates/cli/main_test.go": {true, true}, "docs/adr/a_test.go": {true, true},
		// A folder that holds a protected path is not one itself.
		"docs/": {false, true}, "internal/dispatcher/": {false, true}, "web/src/app/": {false, true}, "site/": {false, true}, ".": {false, true},
	} {
		if got := protectedPath(name); got != want.protected {
			t.Errorf("protected(%q) = %v", name, got)
		}
		if got := holdsProtected(name, nil); got != want.holds {
			t.Errorf("holdsProtected(%q) = %v", name, got)
		}
	}
}

// Each file of the list is named in testdata/protected-files.txt, and a test of
// docs/ looks that it is there: a file that is moved or renamed fails until the
// list has its new name, instead of becoming open.
func TestEachFileOfTheListIsNamed(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/protected-files.txt")
	if err != nil {
		t.Fatal(err)
	}
	named := strings.Fields(string(data))
	for _, name := range named {
		if !protectedPath(name) {
			t.Errorf("%s is open", name)
		}
	}
	for _, p := range protectedPaths {
		// The repository has no .claude/ yet.
		if p != ".claude" && !slices.ContainsFunc(named, func(name string) bool { return covered([]string{p}, name) }) {
			t.Errorf("no file of %s is named", p)
		}
	}
}

// The paths of the 95 handovers for a protected path from 2026-12-25 to 27, as
// their reasons name them. Of the three reasons that were cut off, 842, 876 and
// 1116, they are all files of the pull request.
func TestTheHandoversOfTheListBefore(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/protected-handovers.json")
	if err != nil {
		t.Fatal(err)
	}
	var handovers []struct {
		Pull        int
		Paths, Gone []string
	}
	if err := json.Unmarshal(data, &handovers); err != nil {
		t.Fatal(err)
	}
	if len(handovers) != 95 {
		t.Fatalf("%d handovers", len(handovers))
	}
	var left []int
	for _, h := range handovers {
		if len(protectedFiles(h.Paths, h.Gone, nil, true, nil)) > 0 {
			left = append(left, h.Pull)
		}
	}
	// 963 was handed over twice.
	want := []int{810, 832, 854, 876, 875, 883, 928, 945, 959, 962, 963, 967, 963, 1002, 1018, 1015, 1019, 1022, 1021, 1020, 1023, 1106, 1119}
	if !slices.Equal(left, want) {
		t.Errorf("left to a person: %d, want %d", left, want)
	}
}

// Of any path a test is not removed or renamed without the line or a person.
func TestATestFileIsNotTakenAway(t *testing.T) {
	t.Parallel()
	for _, f := range []string{"scripts/filesize/filesize_test.go", "internal/webauth/webauth_test.go", "site/tests/manual-words.spec.ts"} {
		files := []string{f}
		if got := protectedFiles(files, files, nil, true, nil); !slices.Equal(got, files) {
			t.Errorf("%s removed: protected %q", f, got)
		}
		if got := protectedFiles(files, files, files, true, nil); len(got) != 0 {
			t.Errorf("%s removed and named: protected %q", f, got)
		}
	}
}

func TestAReasonNamesTheFirstProtectedPaths(t *testing.T) {
	t.Parallel()
	var files []string
	for i := range maxProtectedNamed + 2 {
		files = append(files, fmt.Sprintf("deploy/%02d.yaml", i))
	}
	why := protectedChanges(12, protectedFiles(append(files, files[0]), nil, nil, true, nil), true)
	if !strings.Contains(why, events.Code(files[maxProtectedNamed-1])+" and 2 more;") || strings.Contains(why, files[maxProtectedNamed]) {
		t.Errorf("reason %q", why)
	}
}

// Of an open path a test may be added and changed; taking one away needs the
// line or a person.
func TestATestOfAnOpenPathIsNotTakenAway(t *testing.T) {
	t.Parallel()
	const spec, moved = "web/src/app/item/item.spec.ts", "web/src/app/item/other.spec.ts"
	for _, c := range []struct {
		name                 string
		files, gone, touches []string
		refused              bool
	}{
		{"added or changed", []string{spec}, nil, nil, false},
		{"removed", []string{spec}, []string{spec}, nil, true},
		{"renamed", []string{moved, spec}, []string{spec}, nil, true},
		{"renamed to no test", []string{"web/src/app/item/item.ts", spec}, []string{spec}, nil, true},
		{"removed and named", []string{spec}, []string{spec}, []string{"web/src/app/item/"}, false},
		{"no test removed", []string{"web/src/app/item/item.ts"}, []string{"web/src/app/item/item.ts"}, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newReactEnv(t, ReactorOptions{})
			e.approveChangingAndRemoving(c.touches, c.gone, c.files...)
			if merged := len(e.host.Merges()) == 1; merged == c.refused {
				t.Errorf("step %s, handovers %q", e.step(), e.handovers())
			}
			if c.refused && (len(e.handovers()) != 1 || !strings.Contains(e.handovers()[0], events.Code(spec))) {
				t.Errorf("handovers %q", e.handovers())
			}
		})
	}
}

// approveChanging brings item 7, whose issue names the paths, to the approval
// of a pull request with these files and green checks.
func (e *reactEnv) approveChanging(touches []string, files ...string) {
	e.t.Helper()
	e.approveChangingAndRemoving(touches, nil, files...)
}

// approveChangingAndRemoving is approveChanging for a pull request that takes
// the files gone away.
func (e *reactEnv) approveChangingAndRemoving(touches, gone []string, files ...string) {
	e.t.Helper()
	if err := e.tracker.AcceptTouching(e.ctx, ref(7), touches...); err != nil {
		e.t.Fatal(err)
	}
	e.react()
	implement := e.take()
	if err := e.host.Push(e.ctx, ref(7), 12, headA, "agent/7-delivery"); err != nil {
		e.t.Fatal(err)
	}
	if err := errors.Join(e.host.SetFiles(repo, 12, files...), e.host.SetGone(repo, 12, gone...)); err != nil {
		e.t.Fatal(err)
	}
	e.finish(implement, `{"number":12,"head_commit":"`+headA+`"}`)
	e.react()
	review := e.take()
	e.checks(events.ConclusionSuccess)
	e.approve(review, headA)
}

func TestAProtectedPathTheAcceptedTextDoesNotNameIsLeftToAPerson(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{CloseIssues: func(string) bool { return true }})
	e.approveChanging([]string{"internal/update/"}, "internal/update/a.go", "deploy/a.yaml", "docs/flow.md")
	want := "the merge was refused: protected_path: " + protectedChanges(12, protectedFiles([]string{"deploy/a.yaml"}, nil, nil, true, nil), true)
	if got := e.handovers(); e.step() != flow.StepHandover || len(e.host.Merges()) != 0 || !slices.Equal(got, []string{want}) {
		t.Fatalf("step %s, merges %+v, handovers %q", e.step(), e.host.Merges(), got)
	}
	e.none()
	// The merge of a person closes the issue.
	e.mergeByHand()
	if e.step() != flow.StepMerged || !slices.Equal(e.closes(), []string{ref(7).String() + " #12"}) {
		t.Errorf("after the merge: step %s, closes %q", e.step(), e.closes())
	}
}

func TestAProtectedPathTheAcceptedTextNamesIsMerged(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.approveChanging([]string{"internal/update/", "go.mod"}, "internal/update/a.go", "go.mod", "docs/flow.md")
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Errorf("step %s, merges %+v, handovers %q", e.step(), e.host.Merges(), e.handovers())
	}
}

// Items in flight end on their version, which does not know the rule.
func TestAnItemOfAnEarlierVersionIsMergedAsBefore(t *testing.T) {
	t.Parallel()
	only, err := flow.NewRegistry(flow.DefaultV11{})
	if err != nil {
		t.Fatal(err)
	}
	e := newReactEnv(t, ReactorOptions{Flows: only})
	e.approveChanging(nil, "deploy/a.yaml")
	if e.step() != flow.StepMerged || len(e.host.Merges()) != 1 {
		t.Errorf("step %s, merges %+v", e.step(), e.host.Merges())
	}
}

func TestTheRuleHoldsForThisRepositoryAndMergesNothingItCannotRead(t *testing.T) {
	t.Parallel()
	guarded := approvedA
	guarded.Protected = &flow.ProtectedMerge{Touches: []string{"internal/update/"}}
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
		{"nothing protected", stubHost{files: []string{"internal/update/a.go"}}, repo, flow.EventMergeDone, ""},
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

// Another repository has the paths of its configuration and no others, with the
// rule of the Touches: line; this one has them on top of the list of the binary.
func TestTheConfigurationProtectsMoreAndNeverLess(t *testing.T) {
	t.Parallel()
	const other = "GravionLabs/sandbox"
	cases := []struct {
		name, repo             string
		listed, touches, files []string
		refused                []string
	}{
		{"no list", other, nil, nil, []string{"go.mod", "secret/a"}, nil},
		{"a folder", other, []string{"secret/"}, nil, []string{"secret/a", "go.mod"}, []string{"secret/a"}},
		{"a file", other, []string{"Makefile"}, nil, []string{"Makefile", "Makefile.in"}, []string{"Makefile"}},
		{"covered", other, []string{"secret"}, []string{"secret/"}, []string{"secret/a"}, nil},
		{"added to the list of the binary", repo, []string{"docs/security.md"}, nil,
			[]string{"docs/security.md", "docs/flow.md", "go.mod"}, []string{"docs/security.md", "go.mod"}},
		{"added and covered", repo, []string{"docs/security.md"}, []string{"docs/"}, []string{"docs/security.md"}, nil},
		{"the list of the binary stays", repo, []string{"secret/"}, []string{"secret/", "scripts/"}, []string{"scripts/verify.sh"}, []string{"scripts/verify.sh"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := approvedA
			m.Protected, m.listed = &flow.ProtectedMerge{Touches: c.touches}, c.listed
			host := &stubHost{reads: []events.PullState{open(headA, "success")}, files: c.files}
			typ, o := (&Reactor{host: host}).merge(context.Background(), store.ItemRef{Repo: c.repo, Number: 7}, m)
			want := flow.EventMergeDone
			if c.refused != nil {
				want = flow.EventMergeRefused
			}
			if typ != want || (c.refused != nil) != (o.Reason == flow.RefusedProtectedPath) {
				t.Fatalf("merge = %s %+v, want %s", typ, o, want)
			}
			for _, f := range c.files {
				if named := strings.Contains(o.Error, events.Code(f)+","); named && !slices.Contains(c.refused, f) {
					t.Errorf("%s named in %q", f, o.Error)
				}
			}
			for _, f := range c.refused {
				if !strings.Contains(o.Error, events.Code(f)) {
					t.Errorf("%s not named in %q", f, o.Error)
				}
			}
			if own := c.repo == repo; o.Error != "" && strings.Contains(o.Error, "never merges") != own {
				t.Errorf("reason %q", o.Error)
			}
		})
	}
}

// The list of another repository merges nothing it cannot read, and a list the
// code host cuts off goes to a person.
func TestAListedPathMergesNothingItCannotRead(t *testing.T) {
	t.Parallel()
	m := approvedA
	m.Protected, m.listed = &flow.ProtectedMerge{}, []string{"secret/"}
	for want, h := range map[string]stubHost{
		flow.EventMergeFailed:  {filesErr: errors.New("HTTP 502")},
		flow.EventMergeRefused: {filesCut: "pull request #12 changes 3001 files"},
	} {
		h.reads = []events.PullState{open(headA, "success")}
		typ, _ := (&Reactor{host: &h}).merge(context.Background(), store.ItemRef{Repo: "GravionLabs/sandbox", Number: 7}, m)
		if typ != want || len(h.merged) != 0 {
			t.Errorf("merge = %s, merged %q; want %s", typ, h.merged, want)
		}
	}
}

func TestTheReactionLoopReadsTheConfiguredPaths(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{ProtectedPaths: func(string) []string { return []string{"docs/security.md"} }})
	e.approveChanging(nil, "docs/security.md")
	want := "the merge was refused: protected_path: " + protectedChanges(12, protectedFiles([]string{"docs/security.md"}, nil, nil, true, []string{"docs/security.md"}), true)
	if got := e.handovers(); e.step() != flow.StepHandover || len(e.host.Merges()) != 0 || !slices.Equal(got, []string{want}) {
		t.Errorf("step %s, merges %+v, handovers %q", e.step(), e.host.Merges(), got)
	}
}

// Every product made from a template runs its workflow files, so no Touches:
// line lets the dispatcher merge a change of one.
func TestTheTemplatesAreNeverMerged(t *testing.T) {
	t.Parallel()
	files := []string{"templates/cli/.github/workflows/ci.yml", "templates/embed.go"}
	touches := []string{"templates/", files[0], files[1], "internal/template/"}
	if got := protectedFiles(append(files, "internal/template/template.go"), nil, touches, true, nil); !slices.Equal(got, files) {
		t.Errorf("left to a person: %q, want %q", got, files)
	}
}
