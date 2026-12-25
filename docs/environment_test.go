package docs_test

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	// A name that ends in an underscore is a prefix, not a variable.
	variableName = regexp.MustCompile(`PARTITION_[A-Z0-9_]*`)
	variableRow  = regexp.MustCompile("^\\| `(PARTITION_[A-Z0-9_]+)` \\|(.*)\\|(.*)\\|$")
	linkTarget   = regexp.MustCompile(`\]\(([^)#]+)`)
	comment      = regexp.MustCompile(`(?m)^\s*(#|//).*$`)
)

// variablesOf returns the variables a file names outside its comment lines.
func variablesOf(content string) []string {
	var names []string
	for _, name := range variableName.FindAllString(comment.ReplaceAllString(content, ""), -1) {
		if !strings.HasSuffix(name, "_") {
			names = append(names, name)
		}
	}
	return names
}

// codeVariables returns every variable of the code, the scripts, deploy/ and
// the workflows, each with the files that name it. The web app runs in a
// browser and reads none.
func codeVariables(t *testing.T) map[string][]string {
	t.Helper()
	var files []string
	for _, folder := range []string{"cmd", "internal", "scripts", "deploy", ".github", "docs"} {
		err := filepath.WalkDir(filepath.Join("..", folder), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				// internal/web/static holds the built web app.
				if entry.Name() == "static" {
					return filepath.SkipDir
				}
				return nil
			}
			// A local deploy/.env is no file of the repository and holds secrets.
			if entry.Name() == ".env" {
				return nil
			}
			// Of docs/ only the tests are code; Markdown describes.
			if filepath.Ext(path) != ".md" && (folder != "docs" || filepath.Ext(path) == ".go") {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	variables := map[string][]string{}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range variablesOf(string(content)) {
			if !slices.Contains(variables[name], file) {
				variables[name] = append(variables[name], file)
			}
		}
	}
	return variables
}

// variableProblems compares the rows of the page with the variables of the
// code. Read by links the files that read a variable, and each has to name it.
func variableProblems(page string, code map[string][]string) []string {
	var problems []string
	listed := map[string]bool{}
	for line := range strings.Lines(page) {
		line = strings.TrimRight(line, "\n")
		m := variableRow.FindStringSubmatch(line)
		if m == nil {
			if strings.HasPrefix(line, "| `") {
				problems = append(problems, "not a row of a variable: "+line)
			}
			continue
		}
		name := m[1]
		if listed[name] {
			problems = append(problems, name+" is listed twice")
		}
		listed[name] = true
		links := linkTarget.FindAllStringSubmatch(m[2], -1)
		if len(links) == 0 || strings.TrimSpace(m[3]) == "" {
			problems = append(problems, name+" needs a reader with a link to its file and a line")
		}
		if code[name] == nil {
			problems = append(problems, name+" is listed and nothing reads it")
			continue
		}
		for _, link := range links {
			if file := filepath.Join("..", strings.TrimPrefix(link[1], "../")); strings.HasPrefix(link[1], "../") && !slices.Contains(code[name], file) {
				problems = append(problems, name+": "+link[1]+" does not name it")
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(code)) {
		if !listed[name] {
			problems = append(problems, name+" of "+code[name][0]+" is not listed")
		}
	}
	return problems
}

func TestEveryVariableIsInTheReferenceAndTheReverse(t *testing.T) {
	t.Parallel()
	code := codeVariables(t)
	if len(code) == 0 {
		t.Fatal("no variable found")
	}
	for _, problem := range variableProblems(read(t, "environment.md"), code) {
		t.Errorf("docs/environment.md: %s", problem)
	}
}

func TestVariableProblems(t *testing.T) {
	t.Parallel()
	// Put together, so that this file names no variable of its own.
	prefix := "PARTITION" + "_"
	code := map[string][]string{prefix + "A": {"../a.sh"}, prefix + "B": {"../b.sh"}}
	page := "| `" + prefix + "A` | x: [`c.sh`](../c.sh) | line |\n| `" + prefix + "GONE` | x: [`a.sh`](../a.sh) | line |\n"
	got := variableProblems(page, code)
	if len(got) != 3 {
		t.Errorf("problems: %v", got)
	}
	if names := variablesOf("# " + prefix + "IN_A_COMMENT\nx=$" + prefix + "READ " + prefix + "PREFIX_"); !slices.Equal(names, []string{prefix + "READ"}) {
		t.Errorf("names: %v", names)
	}
}
