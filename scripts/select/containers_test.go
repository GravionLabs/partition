package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// noContainers names the files that usingContainers returns and that start and
// stop no container, each with the reason. A file is named and not a folder, so
// a new file of the same package is looked at again.
var noContainers = map[string]string{
	"docs/backup_test.go":                  "a docker of its own in the PATH",
	"internal/github/source_test.go":       "docker is a tag of an item",
	"internal/leftovers/leftovers_test.go": "a docker of its own in the PATH",
	"internal/worker/leftovers_test.go":    "a fake in place of docker",
	"scripts/select/containers_test.go":    "the sources of its own cases",
	"scripts/select/leaves_test.go":        "runs verify.sh with a docker of its own in the PATH",
	"scripts/select/light_test.go":         "a docker of its own in the PATH of verify.sh",
	"scripts/select/main_test.go":          "a docker of its own in the PATH of verify.sh",
	"scripts/select/parts_test.go":         "runs verify.sh with a docker of its own in the PATH",
	"scripts/select/turn_test.go":          "runs verify.sh with a docker of its own in the PATH",
	"scripts/select/workflow_test.go":      "runs a verify.sh of its own that only writes what it was given",
}

var (
	// dockerCalled matches a string that is the command docker or a line of a
	// shell that runs it, not a tag such as needs:docker or a sentence.
	dockerCalled = regexp.MustCompile(`(?m)(^\s*|[;&|(]\s*)docker(\s|$)`)
	// dockerInScript matches a line of a script that is no comment and names docker.
	dockerInScript = regexp.MustCompile(`(?m)^[^#\n]*\bdocker\b`)
)

// usingContainers returns the Go files that may start a container: a test file,
// or a file of a helper for tests (a folder named *test), that holds the command
// docker, runs a script of scripts that names it, imports a library for
// containers or internal/leftovers, which removes them, or imports a helper that
// does one of these. files are named by their path in the repository.
func usingContainers(t *testing.T, files map[string]string, scripts map[string]string) []string {
	t.Helper()
	docker := map[string]bool{} // base name of a script
	for name, content := range scripts {
		if dockerInScript.MatchString(content) {
			docker[path.Base(name)] = true
		}
	}
	found := map[string]bool{}
	imports := map[string][]string{} // file, the helpers it imports
	for name, source := range files {
		if !strings.HasSuffix(name, "_test.go") && !strings.HasSuffix(path.Dir(name), "test") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, source, 0)
		if err != nil {
			t.Fatal(err)
		}
		runs := false
		for _, i := range f.Imports {
			at, _ := strconv.Unquote(i.Path.Value)
			switch {
			case at == "os/exec":
				runs = true
			case strings.Contains(at, "testcontainers"), strings.HasPrefix(at, "github.com/docker/"),
				strings.HasSuffix(at, "/partition/internal/leftovers"):
				found[name] = true
			case strings.HasSuffix(at, "test"):
				if _, of, ok := strings.Cut(at, "/partition/"); ok {
					imports[name] = append(imports[name], of)
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
				v, err := strconv.Unquote(l.Value)
				// The name of a script is also data, of a diff for example, in a
				// file that runs nothing.
				if err == nil && (dockerCalled.MatchString(v) || runs && docker[path.Base(v)]) {
					found[name] = true
				}
			}
			return true
		})
	}
	// Helpers that import helpers.
	for again := true; again; {
		again = false
		for name, helpers := range imports {
			used := func(helper string) bool {
				for other := range found {
					if path.Dir(other) == helper && !strings.HasSuffix(other, "_test.go") {
						return true
					}
				}
				return false
			}
			if !found[name] && slices.ContainsFunc(helpers, used) {
				found[name], again = true, true
			}
		}
	}
	return slices.Sorted(maps.Keys(found))
}

func TestContainerPackagesRunAlone(t *testing.T) {
	t.Parallel()
	files, scripts := map[string]string{}, map[string]string{}
	err := filepath.WalkDir(root, func(at string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, at)
		if err != nil {
			return err
		}
		if d.IsDir() {
			// What go list ignores, and what npm installs.
			if base := d.Name(); name != "." && (base == "node_modules" || base == "testdata" || strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		into := files
		switch path.Ext(name) {
		case ".go":
		case ".sh":
			into = scripts
		default:
			return nil
		}
		content, err := os.ReadFile(at)
		into[filepath.ToSlash(name)] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(root, "scripts/verify.sh"))
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^\s*(.*)\) alone\+=`).FindStringSubmatch(string(script))
	if line == nil {
		t.Fatal("verify.sh names no package that runs alone")
	}
	var alone []string
	for _, p := range strings.Split(line[1], "|") {
		alone = append(alone, strings.TrimPrefix(strings.TrimSpace(p), "*/partition/"))
	}
	used := usingContainers(t, files, scripts)
	for _, name := range used {
		if !slices.Contains(alone, path.Dir(name)) && noContainers[name] == "" {
			t.Errorf("%s may start containers: verify.sh has to run %s alone, or noContainers says why it starts none", name, path.Dir(name))
		}
	}
	for _, dir := range alone {
		if !slices.ContainsFunc(used, func(name string) bool { return path.Dir(name) == dir && noContainers[name] == "" }) {
			t.Errorf("verify.sh runs %s alone, but none of its tests is found to use containers", dir)
		}
	}
	for name := range noContainers {
		if !slices.Contains(used, name) || slices.Contains(alone, path.Dir(name)) {
			t.Errorf("noContainers names %s without a need", name)
		}
	}
}

func TestUsingContainersFindsANewPackage(t *testing.T) {
	t.Parallel()
	source := func(imports, body string) string {
		return "package x\n" + imports + "\nfunc f() { " + body + " }\n"
	}
	got := usingContainers(t, map[string]string{
		"command/a_test.go":     source(`import "os/exec"`, `exec.Command("docker", "run")`),
		"shell/a_test.go":       source("", `_ = "#!/bin/sh\ndocker compose up\n"`),
		"script/a_test.go":      source(`import _ "os/exec"`, `_ = "../scripts/up.sh"`),
		"data/a_test.go":        source("", `_ = "scripts/up.sh"`),
		"library/a_test.go":     source(`import _ "github.com/testcontainers/testcontainers-go"`, ""),
		"leftover/a_test.go":    source(`import _ "github.com/GravionLabs/partition/internal/leftovers"`, ""),
		"helped/a_test.go":      source(`import _ "github.com/GravionLabs/partition/further/uptest"`, ""),
		"further/uptest/a.go":   source(`import _ "github.com/GravionLabs/partition/internal/boxtest"`, ""),
		"internal/boxtest/a.go": source("", `_ = "docker"`),
		"tag/a_test.go":         source(`import _ "os/exec"`, `_, _ = "needs:docker", "../scripts/plain.sh"`),
		"binary/a.go":           source("", `_ = "docker"`),
	}, map[string]string{
		"scripts/up.sh":    "#!/bin/sh\ndocker compose up\n",
		"scripts/plain.sh": "#!/bin/sh\n# needs no docker\necho\n",
	})
	want := []string{"command/a_test.go", "further/uptest/a.go", "helped/a_test.go", "internal/boxtest/a.go",
		"leftover/a_test.go", "library/a_test.go", "script/a_test.go", "shell/a_test.go"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
