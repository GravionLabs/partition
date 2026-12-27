package filesize_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"
)

// funcLimit is the most lines a function has in a Go file that is no test.
const funcLimit = 100

// longerFuncs are the functions above the limit with their lines, by file and
// name with its receiver. The list only shrinks: no function is added and no
// number is raised.
var longerFuncs = map[string]int{
	"cmd/partition/issue.go issueCommand":                                   129,
	"cmd/partition/kept.go keptCommand":                                     136,
	"cmd/partition/pause.go pauseCommand":                                   103,
	"cmd/partition/revert.go revertCommand":                                 180,
	"cmd/partition/settings.go configImport":                                111,
	"cmd/partition/settingsrepo.go repoCommand":                             339,
	"cmd/partition/status.go printStatus":                                   253,
	"cmd/partition/store.go storeCommand":                                   178,
	"cmd/partition/task.go taskCommand":                                     194,
	"cmd/partition/update.go updateCommand":                                 134,
	"cmd/partition/worker.go workerCommand":                                 161,
	"internal/config/flows.go (*File).resolve":                              133,
	"internal/dispatcher/act.go (*Reactor).act":                             275,
	"internal/dispatcher/act.go (*Reactor).pending":                         145,
	"internal/dispatcher/codescanning.go (*Reactor).reportRepoCodeScanning": 121,
	"internal/dispatcher/decide.go (*Reactor).decide":                       192,
	"internal/dispatcher/dependency.go (*Reactor).reportDependencyRepo":     112,
	"internal/dispatcher/merge.go (*Reactor).merge":                         130,
	"internal/dispatcher/pattern.go (*Reactor).noticePatterns":              126,
	"internal/dispatcher/periodreport.go readReport":                        104,
	"internal/dispatcher/read.go (*Server).writeStream":                     112,
	"internal/dispatcher/read.go readState":                                 137,
	"internal/dispatcher/refine.go startRefine":                             124,
	"internal/dispatcher/refineissue.go (*Reactor).showRefine":              145,
	"internal/dispatcher/refinerelease.go (*Reactor).releaseByComment":      116,
	"internal/dispatcher/refinesplit.go (*Reactor).releaseSplit":            105,
	"internal/dispatcher/rhythm.go (*Reactor).startRhythm":                  153,
	"internal/dispatcher/server.go New":                                     101,
	"internal/dispatcher/settings.go (*Server).changeSettingHandler":        101,
	"internal/dispatcher/show.go ShowTask":                                  164,
	"internal/dispatcher/webapi.go (*Server).webHandler":                    108,
	"internal/flow/describe.go describeDefault":                             111,
	"internal/github/source.go (*Source).ObserveItem":                       150,
	"internal/mcp/tools.go (*Server).stateTool":                             161,
	"internal/report/compare.go (Comparison).Markdown":                      110,
	"internal/report/findings.go buildFindings":                             107,
	"internal/report/markdown.go (Report).Markdown":                         117,
	"internal/report/report.go build":                                       147,
	"internal/report/report.go buildItem":                                   154,
	"internal/signin/signin.go Login":                                       107,
	"internal/store/jobs.go (*Store).claim":                                 194,
	"internal/store/notify.go (*Store).CollectNotifications":                144,
	"internal/store/read.go (*Store).ReadState":                             212,
	"internal/store/report.go (*Store).Records":                             210,
	"internal/store/users.go (*Store).RegisterWorker":                       101,
	"internal/worker/course.go shellCommands":                               129,
	"internal/worker/git.go (*repositories).prepare":                        102,
	"internal/worker/guard.go guardFor":                                     187,
	"internal/worker/job.go (*Worker).session":                              127,
	"internal/worker/leftovers.go (*repositories).removeContainers":         109,
	"internal/worker/worker.go (*Worker).Run":                               382,
	"scripts/select/main.go selection":                                      188,
}

// funcLines adds the lines of every function and method of a file to lines,
// counted from func to the closing brace. A function literal is part of the
// function around it.
func funcLines(file string, src []byte, lines map[string]int) error {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	// The lines of the file itself, whatever a //line directive says.
	line := func(pos token.Pos) int { return fset.PositionFor(pos, false).Line }
	seen := map[string]int{}
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		name := fn.Name.Name
		if fn.Recv != nil {
			name = "(" + types.ExprString(fn.Recv.List[0].Type) + ")." + name
		}
		// A file may have several functions named init: the later ones
		// are numbered, so that none hides behind another.
		if seen[name]++; seen[name] > 1 {
			name = fmt.Sprintf("%s#%d", name, seen[name])
		}
		lines[file+" "+name] = line(fn.Body.Rbrace) - line(fn.Type.Func) + 1
	}
	return nil
}

// funcFaults compares the lines of the functions with the limit and the list.
func funcFaults(funcs, listed map[string]int) []string {
	const how = "give a step a function of its own with a name, do not cut by lines"
	var out []string
	for _, fn := range slices.Sorted(maps.Keys(funcs)) {
		lines := funcs[fn]
		was, ok := listed[fn]
		switch {
		case !ok && lines > funcLimit:
			out = append(out, fmt.Sprintf("%s has %d lines, more than %d: %s", fn, lines, funcLimit, how))
		case ok && lines > was:
			out = append(out, fmt.Sprintf("%s grew from %d to %d lines: %s; the number is not raised", fn, was, lines, how))
		case ok && lines <= funcLimit:
			out = append(out, fmt.Sprintf("%s has %d lines, at most %d: take it out of the list", fn, lines, funcLimit))
		case ok && lines < was:
			out = append(out, fmt.Sprintf("%s shrank from %d to %d lines: lower its number in the list", fn, was, lines))
		}
	}
	for _, fn := range slices.Sorted(maps.Keys(listed)) {
		if _, ok := funcs[fn]; !ok {
			out = append(out, fmt.Sprintf("%s is gone: take it out of the list", fn))
		}
	}
	return out
}

func TestGoFunctionsHaveAtMostTheLimitOfLines(t *testing.T) {
	t.Parallel()
	funcs := map[string]int{}
	for name, data := range sources(t) {
		if err := funcLines(name, data, funcs); err != nil {
			t.Fatal(err)
		}
	}
	for _, fault := range funcFaults(funcs, longerFuncs) {
		t.Errorf("%s (scripts/filesize/function_test.go)", fault)
	}
}

func TestFuncLines(t *testing.T) {
	t.Parallel()
	// body is n lines of statements.
	body := func(n int) string { return strings.Repeat("\t_ = 0\n", n) }
	tests := []struct {
		name, src string
		want      map[string]int
	}{
		{
			"from func to the closing brace, without the comment above",
			"// f does.\nfunc f() {\n" + body(3) + "}\n",
			map[string]int{"a.go f": 5},
		},
		{"one line", "func f() {}\n", map[string]int{"a.go f": 1}},
		{
			"a signature over several lines",
			"func f(\n\ta int,\n) {\n}\n",
			map[string]int{"a.go f": 4},
		},
		{
			"a method with its receiver",
			"type T[K any] struct{}\n\nfunc (t T[K]) f() {}\n\nfunc (t *T[K]) g() {}\n",
			map[string]int{"a.go (T[K]).f": 1, "a.go (*T[K]).g": 1},
		},
		{
			"a function literal is part of the function around it",
			"func f() {\n\tg := func() {\n" + body(3) + "\t}\n\tg()\n}\n",
			map[string]int{"a.go f": 8},
		},
		{"no body", "func f()\n", map[string]int{}},
		{
			"two of the same name",
			"func init() {}\n\nfunc init() {\n}\n",
			map[string]int{"a.go init": 1, "a.go init#2": 2},
		},
		{
			"a line directive",
			"func f() {\n//line b.go:500\n}\n",
			map[string]int{"a.go f": 3},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := map[string]int{}
			if err := funcLines("a.go", []byte("package a\n\n"+tt.src), got); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(got, tt.want) {
				t.Errorf("funcLines = %v, want %v", got, tt.want)
			}
		})
	}
	if err := funcLines("a.go", []byte("package a\n\nfunc {"), map[string]int{}); err == nil {
		t.Error("a file that does not parse has no error")
	}
}

func TestFuncFaults(t *testing.T) {
	t.Parallel()
	const f = "a.go (*T).f"
	const how = "give a step a function of its own with a name, do not cut by lines"
	tests := []struct {
		name          string
		funcs, listed map[string]int
		want          []string
	}{
		{"at the limit of 100", map[string]int{f: 100}, nil, nil},
		{"a new function of 101", map[string]int{f: 101}, nil, []string{"has 101 lines, more than 100", how}},
		{"listed as it is", map[string]int{f: 200}, map[string]int{f: 200}, nil},
		{"a listed function that grew", map[string]int{f: 201}, map[string]int{f: 200}, []string{"grew from 200 to 201", how}},
		{"a listed function that shrank", map[string]int{f: 150}, map[string]int{f: 200}, []string{"lower its number"}},
		{"a listed function at the limit", map[string]int{f: 100}, map[string]int{f: 200}, []string{"take it out of the list"}},
		{"a listed function that is gone", nil, map[string]int{f: 200}, []string{"is gone: take it out of the list"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := funcFaults(tt.funcs, tt.listed)
			wanted := 0
			if tt.want != nil {
				wanted = 1
			}
			if len(got) != wanted {
				t.Fatalf("funcFaults = %q, want %d faults", got, wanted)
			}
			for _, want := range tt.want {
				if !strings.Contains(got[0], want) {
					t.Errorf("funcFaults = %q, want %q", got[0], want)
				}
			}
		})
	}
}
