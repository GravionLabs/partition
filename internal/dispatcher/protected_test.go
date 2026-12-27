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
		{"the web app and the glossary", []string{"GLOSSARY.md", "web/src/app/item/item.ts", "web/src/index.html"}, nil, nil},
		{"a closed file of the web app", []string{"web/src/main.ts", "web/src/app/app.ts"}, nil, []string{"web/src/main.ts"}},
		{"the entries of long files and functions", []string{"scripts/filesize/longer/go/internal+a.go.lines", "scripts/filesize/longer/funcs/internal+a.go+T.f.lines"}, nil, nil},
		{"the limits and the rule", []string{"scripts/filesize/filesize_test.go", "scripts/filesize/function_test.go", "scripts/filesize/entries_test.go", "scripts/changed-paths.json"}, nil, []string{"scripts/filesize/filesize_test.go", "scripts/filesize/function_test.go", "scripts/filesize/entries_test.go", "scripts/changed-paths.json"}},
		{"Go among the entries", []string{"scripts/filesize/longer/go/x_test.go", "scripts/filesize/longer/x.go"}, nil, []string{"scripts/filesize/longer/go/x_test.go", "scripts/filesize/longer/x.go"}},
		{"what does not build the site", []string{"site/.gitignore", "site/public/social-preview.svg", "site/tests/manual-words.spec.ts"}, nil, nil},
		{"what builds the site", []string{"site/package.json", "site/astro.config.mjs", "site/pictures.mjs"}, nil, []string{"site/package.json", "site/astro.config.mjs", "site/pictures.mjs"}},
		{"a test below docs/", []string{"docs/a_test.go"}, nil, []string{"docs/a_test.go"}},
		{"workflow files", []string{".github/workflows/ci.yml"}, []string{".github/"}, []string{".github/workflows/ci.yml"}},
		{"the list", []string{"internal/dispatcher/protected.go"}, []string{"internal/dispatcher/protected.go"}, []string{"internal/dispatcher/protected.go"}},
		{"the ADRs", []string{"docs/adr/0009-x.md"}, []string{"docs/"}, []string{"docs/adr/0009-x.md"}},
		{"the gate", []string{"scripts/verify.sh", "scripts/demo.sh"}, []string{"scripts/"}, []string{"scripts/verify.sh"}},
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

func TestAnOpenedTestFileIsNotTakenAway(t *testing.T) {
	// An entry is no test: its file or function got short, and it is deleted.
	entry := []string{"scripts/filesize/longer/go/internal+a.go.lines"}
	if got := protectedFiles(entry, entry, nil, true, nil); len(got) != 0 {
		t.Errorf("%s removed: protected %q", entry[0], got)
	}
	for _, f := range []string{"site/tests/manual-words.spec.ts"} {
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
	var files []string
	for i := range maxProtectedNamed + 2 {
		files = append(files, fmt.Sprintf("internal/%02d.go", i))
	}
	why := protectedChanges(12, protectedFiles(append(files, files[0]), nil, nil, true, nil), true)
	if !strings.Contains(why, events.Code(files[maxProtectedNamed-1])+" and 2 more;") || strings.Contains(why, files[maxProtectedNamed]) {
		t.Errorf("reason %q", why)
	}
}

// Of an open path a test may be added and changed; taking one away needs the
// line or a person.
func TestATestOfAnOpenPathIsNotTakenAway(t *testing.T) {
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
	e := newReactEnv(t, ReactorOptions{CloseIssues: func(string) bool { return true }})
	e.approveChanging([]string{"internal/flow/"}, "internal/flow/a.go", "internal/store/a.go", "docs/flow.md")
	want := "the merge was refused: protected_path: " + protectedChanges(12, protectedFiles([]string{"internal/store/a.go"}, nil, nil, true, nil), true)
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

// Another repository has the paths of its configuration and no others, with the
// rule of the Touches: line; this one has them on top of the list of the binary.
func TestTheConfigurationProtectsMoreAndNeverLess(t *testing.T) {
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
	files := []string{"templates/cli/.github/workflows/ci.yml", "templates/embed.go"}
	touches := []string{"templates/", files[0], files[1], "internal/template/"}
	if got := protectedFiles(append(files, "internal/template/template.go"), nil, touches, true, nil); !slices.Equal(got, files) {
		t.Errorf("left to a person: %q, want %q", got, files)
	}
}
