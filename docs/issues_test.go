package docs_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
)

var (
	// labelName is the name of a constant that holds a label. A Setting...
	// constant holds the name of a setting.
	labelName = regexp.MustCompile(`^Label[A-Z]|Label$`)
	// writtenMark is a mark in the code or a prompt, up to what is filled in.
	writtenMark = regexp.MustCompile("<!-- (partition|ready):[^%\n\"`]*")
	wholeSpan   = regexp.MustCompile("^`([^`]+)`$")
)

// eachSource calls goFile with every file of the binary and prompt with every
// prompt. internal/fake and internal/demo hold invented data.
func eachSource(t *testing.T, goFile func(*ast.File), prompt func(string)) {
	t.Helper()
	for _, folder := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join("..", folder), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if name := entry.Name(); name == "fake" || name == "demo" || name == "static" || name == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			switch {
			case strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go"):
				file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
				if err != nil {
					return err
				}
				goFile(file)
			case filepath.Base(filepath.Dir(path)) == "prompts" && strings.HasSuffix(path, ".md"):
				prompt(read(t, path))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func literal(e ast.Expr) (string, bool) {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(l.Value)
	return value, err == nil
}

// labelsOf are the labels a file names: in a constant of a label, as the kind
// of an issue and in the labels of an issue it writes.
func labelsOf(file *ast.File) []string {
	var found []string
	add := func(e ast.Expr) {
		if value, ok := literal(e); ok {
			found = append(found, value)
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ValueSpec:
			for i, name := range n.Names {
				if i < len(n.Values) && labelName.MatchString(name.Name) && !strings.HasPrefix(name.Name, "Setting") {
					add(n.Values[i])
				}
			}
		case *ast.CallExpr:
			if s, ok := n.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "isKind" && len(n.Args) == 1 {
				add(n.Args[0])
			}
		case *ast.KeyValueExpr:
			if key, ok := literal(n.Key); ok && key == "labels" {
				if list, ok := n.Value.(*ast.CompositeLit); ok {
					for _, e := range list.Elts {
						add(e)
					}
				}
			}
		}
		return true
	})
	return found
}

// firstColumn returns the code spans in the first column of the table of a
// section of docs/issues.md.
func firstColumn(t *testing.T, section string) []string {
	t.Helper()
	_, text, found := strings.Cut(read(t, "issues.md"), "\n## "+section+"\n")
	if !found {
		t.Fatalf("docs/issues.md has no section %q", section)
	}
	text, _, _ = strings.Cut(text, "\n## ")
	var out []string
	for line := range strings.Lines(text) {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cell, _, _ := strings.Cut(line[1:], "|")
		if m := wholeSpan.FindStringSubmatch(strings.TrimSpace(cell)); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

func TestTheLabelsOfTheIssuePageAreThoseOfTheCode(t *testing.T) {
	t.Parallel()
	code := map[string]bool{}
	for _, label := range append(config.DefaultLabels().Skip, config.DefaultLabels().Accept) {
		code[label] = true
	}
	eachSource(t, func(file *ast.File) {
		for _, label := range labelsOf(file) {
			code[label] = true
		}
	}, func(string) {})

	page := map[string]bool{}
	for _, label := range firstColumn(t, "Labels") {
		label = strings.TrimSuffix(label, "<tag>")
		if page[label] {
			t.Errorf("docs/issues.md lists %q twice", label)
		}
		page[label] = true
	}
	want, got := slices.Sorted(maps.Keys(code)), slices.Sorted(maps.Keys(page))
	if !slices.Equal(want, got) {
		t.Errorf("docs/issues.md lists the labels %q, the code has %q", got, want)
	}
}

// markProblems compares the marks of the page with the beginnings the code
// writes. A beginning that ends at "partition: " is followed by what only the
// run knows, so it stands for a row with a placeholder there.
func markProblems(rows, written []string) []string {
	var problems []string
	matches := func(row, mark string) bool {
		rest, ok := strings.CutPrefix(row, mark)
		return ok && (!strings.HasSuffix(mark, ": ") || !strings.HasPrefix(mark, "<!-- partition") || strings.HasPrefix(rest, "<"))
	}
	for _, mark := range written {
		if !slices.ContainsFunc(rows, func(row string) bool { return matches(row, mark) }) {
			problems = append(problems, "not listed: "+mark)
		}
	}
	for _, row := range rows {
		if !slices.ContainsFunc(written, func(mark string) bool { return matches(row, mark) }) {
			problems = append(problems, "the code writes no "+row)
		}
	}
	return problems
}

func TestTheMarksOfTheIssuePageAreThoseOfTheCode(t *testing.T) {
	t.Parallel()
	var written []string
	add := func(text string) {
		for _, mark := range writtenMark.FindAllString(text, -1) {
			if !slices.Contains(written, mark) {
				written = append(written, mark)
			}
		}
	}
	eachSource(t, func(file *ast.File) {
		ast.Inspect(file, func(n ast.Node) bool {
			if e, ok := n.(ast.Expr); ok {
				if value, ok := literal(e); ok && strings.HasPrefix(value, "<!--") {
					add(value)
				}
			}
			return true
		})
	}, add)
	if len(written) < 10 {
		t.Fatalf("only %d marks found: %q", len(written), written)
	}
	for _, problem := range markProblems(firstColumn(t, "Marks"), written) {
		t.Errorf("docs/issues.md: %s", problem)
	}
}

func TestMarkProblems(t *testing.T) {
	t.Parallel()
	written := []string{"<!-- partition: ", "<!-- partition: report -->", "<!-- ready: sha256="}
	rows := []string{"<!-- partition: <event key> -->", "<!-- partition: report -->", "<!-- ready: sha256=<64 hex> -->"}
	if got := markProblems(rows, written); len(got) != 0 {
		t.Errorf("problems: %q", got)
	}
	// Without its row the generic beginning is not met by another one, and an
	// invented row is not met by it.
	got := markProblems([]string{"<!-- partition: gone -->", "<!-- partition: report -->", "<!-- ready: sha256=x -->"}, written)
	if len(got) != 2 {
		t.Errorf("problems: %q", got)
	}
}
