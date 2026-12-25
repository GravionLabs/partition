// Command select says what of the gate a change can affect, for
// scripts/verify.sh --changed. The packages of a changed Go or embedded file
// come from Go itself; scripts/changed-paths.json has the rules for what Go does
// not see. In doubt everything runs.
//
// On standard output it writes "all=1", or "all=0", "web=all|build|none",
// "site=1|0", "pictures=1|0" and a "package=./<folder>" for each package to test; on standard error what runs,
// what is left out and why.
//
// It uses the standard library only and is one file: on a pull request CI runs
// the one of the base commit, outside the module.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// webPackage embeds the web app: what reaches it needs the app built.
const webPackage = "internal/web"

type rules struct {
	// Everything runs when one of these paths changes.
	Everything []struct {
		Paths []string `json:"paths"`
		Why   string   `json:"why"`
	} `json:"everything"`
	// Rules add up: every one that matches a path applies.
	Rules []rule `json:"rules"`
	// Starts says what the tests of a package run without importing it.
	Starts []start `json:"starts"`
}

type start struct {
	Package string `json:"package"`
	Runs    string `json:"runs"`
	Why     string `json:"why"`
}

type rule struct {
	Paths []string `json:"paths"`
	// Tests are packages to test; Changes are packages that count as changed,
	// so that what depends on them is tested too.
	Tests   []string `json:"tests"`
	Changes []string `json:"changes"`
	// Web says to lint, test and build the web app.
	Web bool `json:"web"`
	// Site says to test and build the public site in site/.
	Site bool `json:"site"`
	// Pictures says to compare the committed pictures with the pages.
	Pictures bool   `json:"pictures"`
	Why      string `json:"why"`
}

// pkg is a package of the module, by its folder in the repository.
type pkg struct {
	// files are the embedded files, relative to the repository.
	files []string
	// deps are the folders of the module the package and its tests import,
	// also indirectly.
	deps map[string]bool
}

type plan struct {
	// all is why everything runs, empty when it does not.
	all string
	// web is "all", "build" or "none".
	web, webWhy string
	// siteWhy is why the site is tested and built, empty when it is not.
	siteWhy string
	// picturesWhy is why the pictures are compared, empty when they are not.
	picturesWhy string
	// tests are the packages to test with the reason of each.
	tests map[string]string
}

// match says whether a pattern of a rule covers a path: a folder ends in a
// slash, "**/" stands for any folder, "*" for a part of a name.
func match(pattern, file string) bool {
	if name, ok := strings.CutPrefix(pattern, "**/"); ok {
		ok, _ := path.Match(name, path.Base(file))
		return ok
	}
	if strings.HasSuffix(pattern, "/") {
		return strings.HasPrefix(file, pattern)
	}
	ok, _ := path.Match(pattern, file)
	return ok
}

func matches(patterns []string, file string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return match(p, file) })
}

// decide returns what the changed files reach.
func decide(r rules, packages map[string]pkg, files []string) plan {
	everything := func(why string) plan {
		p := plan{all: why, web: "all", webWhy: why, siteWhy: why, picturesWhy: why, tests: map[string]string{}}
		for folder := range packages {
			p.tests[folder] = why
		}
		return p
	}
	p := plan{web: "none", webWhy: "no file of web/ changed and no test to run needs the app", tests: map[string]string{}}
	changed := map[string]string{} // package folder, the file that changed it
	test := func(folder, why string) {
		if p.tests[folder] == "" {
			p.tests[folder] = why
		}
	}
	for _, file := range files {
		for _, e := range r.Everything {
			if matches(e.Paths, file) {
				return everything(file + " changed: " + e.Why)
			}
		}
		known := false
		for folder, k := range packages {
			if slices.Contains(k.files, file) || (path.Ext(file) == ".go" && path.Dir(file) == folder) {
				changed[folder], known = file, true
			}
			// Test data belongs to the tests of its package alone.
			if strings.HasPrefix(file, folder+"/testdata/") {
				test(folder, file+" changed")
				known = true
			}
		}
		if path.Ext(file) == ".go" && !known {
			return everything(file + " changed: it is a Go file of no package, perhaps of a removed one")
		}
		for _, rule := range r.Rules {
			if !matches(rule.Paths, file) {
				continue
			}
			known = true
			why := file + " changed: " + rule.Why
			for _, folder := range rule.Tests {
				if _, ok := packages[folder]; !ok {
					return everything("a rule names " + folder + ", which is no package")
				}
				test(folder, why)
			}
			for _, folder := range rule.Changes {
				if _, ok := packages[folder]; !ok {
					return everything("a rule names " + folder + ", which is no package")
				}
				changed[folder] = file
			}
			if rule.Web {
				p.web, p.webWhy = "all", why
			}
			if rule.Site && p.siteWhy == "" {
				p.siteWhy = why
			}
			if rule.Pictures && p.picturesWhy == "" {
				p.picturesWhy = why
			}
		}
		if !known {
			return everything(file + " changed: no rule knows it")
		}
	}
	// reaches returns the changed package a package is or imports.
	reaches := func(folder string) (string, bool) {
		var found []string
		for c := range changed {
			if c == folder || packages[folder].deps[c] {
				found = append(found, c)
			}
		}
		slices.Sort(found)
		if len(found) == 0 {
			return "", false
		}
		if slices.Contains(found, folder) {
			return folder, true
		}
		return found[0], true
	}
	for folder := range packages {
		if c, ok := reaches(folder); ok {
			why := changed[c] + " changed"
			if c != folder {
				why += ": it depends on " + c
			}
			test(folder, why)
		}
	}
	for _, s := range r.Starts {
		if _, ok := packages[s.Runs]; !ok {
			return everything("a rule names " + s.Runs + ", which is no package")
		}
		if _, ok := packages[s.Package]; !ok {
			return everything("a rule names " + s.Package + ", which is no package")
		}
		if c, ok := reaches(s.Runs); ok {
			test(s.Package, changed[c]+" changed: "+s.Why)
		}
	}
	if p.web == "none" {
		needs := func(folder string) bool { return folder == webPackage || packages[folder].deps[webPackage] }
		for _, folder := range sorted(p.tests) {
			started := slices.ContainsFunc(r.Starts, func(s start) bool { return s.Package == folder && needs(s.Runs) })
			if needs(folder) || started {
				p.web, p.webWhy = "build", "the tests of "+folder+" need the app embedded"
				break
			}
		}
	}
	return p
}

func sorted[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func output(dir, name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// load returns the packages of the module in repo.
func load(repo string) (map[string]pkg, error) {
	out, err := output(repo, "go", "list", "-json=ImportPath,Dir,Deps,TestImports,XTestImports,EmbedFiles,TestEmbedFiles,XTestEmbedFiles,Module", "./...")
	if err != nil {
		return nil, err
	}
	type listed struct {
		ImportPath, Dir                             string
		Deps, TestImports, XTestImports             []string
		EmbedFiles, TestEmbedFiles, XTestEmbedFiles []string
		Module                                      struct{ Dir string }
	}
	byPath := map[string]listed{}
	for d := json.NewDecoder(bytes.NewReader(out)); ; {
		var l listed
		if err := d.Decode(&l); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, err
		}
		byPath[l.ImportPath] = l
	}
	folder := func(l listed) (string, error) {
		rel, err := filepath.Rel(l.Module.Dir, l.Dir)
		return filepath.ToSlash(rel), err
	}
	packages := map[string]pkg{}
	for _, l := range byPath {
		at, err := folder(l)
		if err != nil {
			return nil, err
		}
		k := pkg{deps: map[string]bool{}}
		for _, f := range slices.Concat(l.EmbedFiles, l.TestEmbedFiles, l.XTestEmbedFiles) {
			k.files = append(k.files, path.Join(at, f))
		}
		imports := slices.Clone(l.Deps)
		for _, t := range slices.Concat(l.TestImports, l.XTestImports) {
			imports = append(append(imports, t), byPath[t].Deps...)
		}
		for _, i := range imports {
			if own, ok := byPath[i]; ok && i != l.ImportPath {
				dep, err := folder(own)
				if err != nil {
					return nil, err
				}
				k.deps[dep] = true
			}
		}
		packages[at] = k
	}
	return packages, nil
}

// changes returns the files that differ from base, also those not committed.
// Without a base it is the merge base with origin/release/next.
func changes(repo, base string) ([]string, error) {
	if base == "" {
		out, err := output(repo, "git", "merge-base", "HEAD", "origin/release/next")
		if err != nil {
			return nil, err
		}
		base = strings.TrimSpace(string(out))
	}
	out, err := output(repo, "git", "rev-parse", "--verify", "--quiet", "--end-of-options", base+"^{commit}")
	if err != nil {
		return nil, fmt.Errorf("no commit %q", base)
	}
	tracked, err := output(repo, "git", "diff", "--name-only", "--no-renames", "-z", strings.TrimSpace(string(out)), "--")
	if err != nil {
		return nil, err
	}
	untracked, err := output(repo, "git", "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	files := strings.FieldsFunc(string(tracked)+string(untracked), func(r rune) bool { return r == 0 })
	slices.Sort(files)
	return slices.Compact(files), nil
}

func readRules(file string) (rules, error) {
	var r rules
	data, err := os.ReadFile(file)
	if err != nil {
		return r, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	// A field this version does not know could narrow a rule.
	d.DisallowUnknownFields()
	return r, d.Decode(&r)
}

func run(repo, rulesFile, base string, stdout, stderr io.Writer) {
	everything := func(why error) {
		fmt.Fprintf(stderr, "select: everything runs: %v\n", why)
		fmt.Fprintln(stdout, "all=1")
	}
	r, err := readRules(rulesFile)
	if err != nil {
		everything(err)
		return
	}
	files, err := changes(repo, base)
	if err != nil {
		everything(err)
		return
	}
	packages, err := load(repo)
	if err != nil {
		everything(err)
		return
	}
	p := decide(r, packages, files)
	if p.all != "" {
		everything(errors.New(p.all))
		return
	}
	fmt.Fprintf(stderr, "select: %d changed file(s)\n", len(files))
	fmt.Fprintln(stderr, "select: runs gofmt and go vet of the whole repository: they always do")
	switch p.web {
	case "all":
		fmt.Fprintf(stderr, "select: runs lint, tests and build of web/: %s\n", p.webWhy)
	case "build":
		fmt.Fprintf(stderr, "select: runs the build of web/, leaves out its lint and tests: %s\n", p.webWhy)
	default:
		fmt.Fprintf(stderr, "select: leaves out web/: %s\n", p.webWhy)
	}
	site := 0
	if p.siteWhy == "" {
		fmt.Fprintln(stderr, "select: leaves out site/: no file of it or of its sources changed")
	} else {
		site = 1
		fmt.Fprintf(stderr, "select: runs tests and build of site/: %s\n", p.siteWhy)
	}
	pictures := 0
	if p.picturesWhy == "" {
		fmt.Fprintln(stderr, "select: leaves out the pictures: nothing that changes the look of the web app changed")
	} else {
		pictures = 1
		fmt.Fprintf(stderr, "select: compares the pictures of the web app: %s\n", p.picturesWhy)
	}
	fmt.Fprintf(stdout, "all=0\nweb=%s\nsite=%d\npictures=%d\n", p.web, site, pictures)
	for _, folder := range sorted(p.tests) {
		fmt.Fprintf(stderr, "select: tests ./%s: %s\n", folder, p.tests[folder])
		fmt.Fprintf(stdout, "package=./%s\n", folder)
	}
	for _, folder := range sorted(packages) {
		if p.tests[folder] == "" {
			fmt.Fprintf(stderr, "select: leaves out ./%s: no changed file reaches it\n", folder)
		}
	}
}

func main() {
	repo := flag.String("repo", ".", "the repository")
	rulesFile := flag.String("rules", "scripts/changed-paths.json", "the rules")
	base := flag.String("base", "", "the commit to compare with, by default the merge base with origin/release/next")
	flag.Parse()
	run(*repo, *rulesFile, *base, os.Stdout, os.Stderr)
}
