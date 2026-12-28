// Command select says what of the gate a change can affect, for
// scripts/verify.sh --changed. The packages of a changed Go or embedded file
// come from Go itself; scripts/changed-paths.json has the rules for what Go does
// not see. In doubt everything runs.
//
// On standard output it writes "all=1", or "all=0", "web=all|build|none",
// "site=1|0" and a "package=./<folder>" for each package to test; on standard error what runs,
// what is left out and why.
//
// With --local, for the gate of a session, it selects less and leaves the rest
// to the checks of the pull request: what is reached only through the files
// embedded in the web package runs its tests that use the app or a browser,
// named by an "only=./<folder>=<pattern of go test -run>", and what is reached
// only by starting the binary does not run.
//
// With --pull, for a pull request into the base, it leaves the packages of
// "after_merge", which build images and start containers, to the run after the
// merge, unless the change is about what these are made of.
//
// With --light, for the light check of a pull request that goes by the merge
// train, it leaves these packages out whatever changed, and does not build the
// app only for tests. The plan then has the line "light=1", by which verify.sh
// starts no database, and a "skip=./<folder>=<pattern of go test -skip>" for the
// slow tests of a package that "leaves" names.
//
// With --step <branch> it selects nothing and says which of the two steps a pull
// request of the branch gets: "light", or "gate" in any doubt.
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
	// Apps are the tests of a package that use the web app or a browser: with
	// --local, the only ones of a package reached through the embedded app.
	Apps []appTests `json:"apps"`
	// NotInApp are the files of web/ that are no part of the built app: with
	// --local, a rule about the app names no test for them.
	NotInApp []string `json:"not_in_app"`
	// AfterMerge are the packages a pull request leaves to the run after the
	// merge, unless a file of their own, one a rule names for them or one of
	// Needs changed: what they only import or start does not run them.
	AfterMerge []afterMerge `json:"after_merge"`
	// Light says which pull requests get the light check.
	Light lightRule `json:"light"`
}

// lightRule is the rule of the light check: a pull request of one of the
// branches gets it, unless it changes one of the paths of Gate.
type lightRule struct {
	Branches []string `json:"branches"`
	Gate     []struct {
		Paths []string `json:"paths"`
		// Tests says that the paths hold for test files too, which are else
		// free as long as they are not taken away.
		Tests bool   `json:"tests"`
		Why   string `json:"why"`
	} `json:"gate"`
	// Leaves are tests the light check leaves to the train, unless File, which
	// holds them, changed.
	Leaves []struct {
		File string   `json:"file"`
		Run  []string `json:"run"`
		Why  string   `json:"why"`
	} `json:"leaves"`
}

type afterMerge struct {
	Package string `json:"package"`
	Why     string `json:"why"`
	Needs   []struct {
		Paths []string `json:"paths"`
		Why   string   `json:"why"`
	} `json:"needs"`
}

// mode says for whom the selection is.
type mode int

const (
	// full is what the change reaches: the runs of CI but those of pull requests.
	full mode = iota
	// session is --local, pull is --pull, light is --light.
	session
	pull
	light
)

type appTests struct {
	Package string   `json:"package"`
	Run     []string `json:"run"`
}

type start struct {
	Package string `json:"package"`
	Runs    string `json:"runs"`
	Why     string `json:"why"`
	// Checks says that with --local the package is left to the checks of the
	// pull request.
	Checks bool `json:"checks"`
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
	Site bool   `json:"site"`
	Why  string `json:"why"`
	// App says that the rule is about the built app: with --local it names no
	// test for a file of not_in_app, and of a package that embeds the app only
	// the tests of apps.
	App bool `json:"app"`
	// Run names the tests that are enough of Tests with --local.
	Run []string `json:"run"`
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
	// tests are the packages to test with the reason of each.
	tests map[string]string
	// only are the packages of which some tests run, and left the packages no
	// test of which runs although a change reaches them: both leave tests to
	// the checks of the pull request, only with --local.
	only map[string]*selected
	left map[string]string
	// light says that the plan is one of the light check, and skip are the tests
	// it leaves out of a package it tests, each with its reason.
	light bool
	skip  map[string]map[string]string
}

type selected struct {
	run map[string]bool
	why string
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
	return selection(r, packages, files, false)
}

// selection is decide, with local the narrower one of the gate of a session.
func selection(r rules, packages map[string]pkg, files []string, local bool) plan {
	everything := func(why string) plan {
		p := plan{all: why, web: "all", webWhy: why, siteWhy: why, tests: map[string]string{}}
		for folder := range packages {
			p.tests[folder] = why
		}
		return p
	}
	p := plan{web: "none", webWhy: noApp, tests: map[string]string{}}
	p.only, p.left = map[string]*selected{}, map[string]string{}
	changed := map[string]string{} // package folder, the file that changed it
	goChanged := map[string]bool{} // packages with a changed Go file
	test := func(folder, why string) {
		if p.tests[folder] == "" {
			p.tests[folder] = why
		}
	}
	// some selects the named tests of a package; without a name it is left.
	some := func(folder string, names []string, why string) {
		if len(names) == 0 {
			if p.left[folder] == "" {
				p.left[folder] = why
			}
			return
		}
		if p.only[folder] == nil {
			p.only[folder] = &selected{run: map[string]bool{}, why: why}
		}
		for _, name := range names {
			p.only[folder].run[name] = true
		}
	}
	ofApp := func(folder string) []string {
		var names []string
		for _, a := range r.Apps {
			if a.Package == folder {
				names = append(names, a.Run...)
			}
		}
		return names
	}
	for _, a := range r.Apps {
		if _, ok := packages[a.Package]; !ok {
			return everything("a rule names " + a.Package + ", which is no package")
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
				goChanged[folder] = goChanged[folder] || path.Ext(file) == ".go"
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
			apart := local && rule.App && matches(r.NotInApp, file)
			for _, folder := range rule.Tests {
				k, ok := packages[folder]
				switch {
				case !ok:
					return everything("a rule names " + folder + ", which is no package")
				case apart:
				case local && rule.App && k.deps[webPackage]:
					some(folder, ofApp(folder), why)
				case local && len(rule.Run) > 0:
					some(folder, rule.Run, why)
				default:
					test(folder, why)
				}
			}
			for _, folder := range rule.Changes {
				if _, ok := packages[folder]; !ok {
					return everything("a rule names " + folder + ", which is no package")
				}
				if !apart {
					changed[folder] = file
				}
			}
			if rule.Web {
				p.web, p.webWhy = "all", why
			}
			if rule.Site && p.siteWhy == "" {
				p.siteWhy = why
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
			// Only the app: no Go file that the package is or imports changed.
			embedded := c == webPackage && folder != webPackage && !goChanged[webPackage] &&
				!slices.ContainsFunc(sorted(changed), func(other string) bool {
					return other != webPackage && (other == folder || packages[folder].deps[other])
				})
			if local && embedded {
				some(folder, ofApp(folder), why+", which only embeds the app")
			} else {
				test(folder, why)
			}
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
			why := changed[c] + " changed: " + s.Why
			if local && s.Checks {
				some(s.Package, nil, why)
			} else {
				test(s.Package, why)
			}
		}
	}
	// What runs as a whole leaves nothing, and what runs in part is not left.
	for folder := range p.tests {
		delete(p.only, folder)
		delete(p.left, folder)
	}
	for folder := range p.only {
		delete(p.left, folder)
	}
	// Whatever else the checks test is named too: what a file that is no part of
	// the app reaches only in the full selection.
	if local {
		for folder, why := range selection(r, packages, files, false).tests {
			if p.tests[folder] == "" && p.only[folder] == nil && p.left[folder] == "" {
				p.left[folder] = why + "; the file is no part of the built app"
			}
		}
	}
	p.buildApp(r, packages)
	return p
}

const noApp = "no file of web/ changed and no test to run needs the app"

// buildApp has the app built when a test to run needs it.
func (p *plan) buildApp(r rules, packages map[string]pkg) {
	if p.web != "none" {
		return
	}
	needs := func(folder string) bool { return folder == webPackage || packages[folder].deps[webPackage] }
	for _, folder := range slices.Sorted(slices.Values(append(sorted(p.tests), sorted(p.only)...))) {
		started := slices.ContainsFunc(r.Starts, func(s start) bool { return s.Package == folder && needs(s.Runs) })
		if needs(folder) || started {
			p.web, p.webWhy = "build", "the tests of "+folder+" need the app embedded"
			return
		}
	}
}

// ofPull is decide for a pull request: without the packages of after_merge.
func ofPull(r rules, packages map[string]pkg, files []string) plan {
	p := decide(r, packages, files)
	if p.all != "" {
		return p
	}
	for _, a := range r.AfterMerge {
		if _, ok := packages[a.Package]; !ok {
			return plan{all: "a rule names " + a.Package + ", which is no package"}
		}
		reached, ok := p.tests[a.Package]
		if !ok {
			continue
		}
		why, names := a.asked(r, packages[a.Package], files)
		switch {
		case why == "":
			p.left[a.Package] = reached
		case len(names) > 0:
			p.only[a.Package] = &selected{run: names, why: why}
		default:
			p.tests[a.Package] = why
			continue
		}
		delete(p.tests, a.Package)
	}
	if p.web == "build" {
		p.web, p.webWhy = "none", noApp
		p.buildApp(r, packages)
	}
	return p
}

// ofLight is ofPull for the light check, which starts no container whatever
// changed and builds the app only when a file of web/ changed.
func ofLight(r rules, packages map[string]pkg, files []string) plan {
	p := ofPull(r, packages, files)
	if p.all != "" {
		return p
	}
	p.light = true
	for _, a := range r.AfterMerge {
		if why, ok := p.tests[a.Package]; ok {
			p.left[a.Package] = why
			delete(p.tests, a.Package)
		}
	}
	if p.web == "build" {
		p.web, p.webWhy = "none", "no file of web/ changed; tests that need the app embedded are skipped"
	}
	p.skip = map[string]map[string]string{}
	for _, l := range r.Light.Leaves {
		folder := path.Dir(l.File)
		if _, ok := packages[folder]; !ok {
			return plan{all: "a rule names " + l.File + ", which is in no package"}
		}
		if p.tests[folder] == "" || slices.Contains(files, l.File) {
			continue
		}
		for _, name := range l.Run {
			if p.skip[folder] == nil {
				p.skip[folder] = map[string]string{}
			}
			p.skip[folder][name] = l.Why
		}
	}
	return p
}

// needsGate says why a pull request of the branch does not get the light check,
// empty when it does. gone are the files it takes away.
func (l lightRule) needsGate(branch string, files, gone []string) string {
	if !slices.ContainsFunc(l.Branches, func(prefix string) bool { return prefix != "" && strings.HasPrefix(branch, prefix) }) {
		return fmt.Sprintf("the branch %q does not go by the merge train", branch)
	}
	if len(files) == 0 {
		return "no changed file is known"
	}
	for _, file := range files {
		test := strings.HasSuffix(file, "_test.go") || strings.HasSuffix(file, ".spec.ts")
		if test && slices.Contains(gone, file) {
			return file + " is a test that is taken away"
		}
		for _, g := range l.Gate {
			if (g.Tests || !test) && matches(g.Paths, file) {
				return file + " changed: " + g.Why
			}
		}
	}
	return ""
}

// step writes which step of CI a pull request of the branch gets.
func step(repo, rulesFile, base, branch string, stdout, stderr io.Writer) {
	why := func() string {
		r, err := readRules(rulesFile)
		if err != nil {
			return err.Error()
		}
		files, err := changes(repo, base)
		if err != nil {
			return err.Error()
		}
		var gone []string
		for _, file := range files {
			if _, err := os.Lstat(filepath.Join(repo, file)); err != nil {
				gone = append(gone, file)
			}
		}
		return r.Light.needsGate(branch, files, gone)
	}()
	if why != "" {
		fmt.Fprintf(stderr, "select: the whole gate: %s\n", why)
		fmt.Fprintln(stdout, "gate")
		return
	}
	fmt.Fprintln(stderr, "select: the light check: the merge train runs the whole gate")
	fmt.Fprintln(stdout, "light")
}

// asked says why a pull request runs the tests of the package, empty when it does
// not. names are the ones that are enough, none for all of them.
func (a afterMerge) asked(r rules, k pkg, files []string) (why string, names map[string]bool) {
	names = map[string]bool{}
	for _, file := range files {
		own := path.Ext(file) == ".go" && path.Dir(file) == a.Package
		if own || slices.Contains(k.files, file) || strings.HasPrefix(file, a.Package+"/testdata/") {
			return file + " changed", nil
		}
		for _, n := range a.Needs {
			if matches(n.Paths, file) {
				return file + " changed: " + n.Why, nil
			}
		}
		for _, rule := range r.Rules {
			if !matches(rule.Paths, file) || !slices.Contains(slices.Concat(rule.Tests, rule.Changes), a.Package) {
				continue
			}
			why = file + " changed: " + rule.Why
			if len(rule.Run) == 0 {
				return why, nil
			}
			for _, name := range rule.Run {
				names[name] = true
			}
		}
	}
	return why, names
}

// lines is the selection as verify.sh reads it.
func (p plan) lines() string {
	if p.all != "" {
		return "all=1\n"
	}
	site := 0
	if p.siteWhy != "" {
		site = 1
	}
	var b strings.Builder
	fmt.Fprintf(&b, "all=0\nweb=%s\nsite=%d\n", p.web, site)
	if p.light {
		b.WriteString("light=1\n")
	}
	for _, folder := range sorted(p.tests) {
		fmt.Fprintf(&b, "package=./%s\n", folder)
	}
	for _, folder := range sorted(p.only) {
		fmt.Fprintf(&b, "only=./%s=^(%s)$\n", folder, strings.Join(sorted(p.only[folder].run), "|"))
	}
	for _, folder := range sorted(p.skip) {
		fmt.Fprintf(&b, "skip=./%s=^(%s)$\n", folder, strings.Join(sorted(p.skip[folder]), "|"))
	}
	return b.String()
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

func run(repo, rulesFile, base string, m mode, stdout, stderr io.Writer) {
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
	var p plan
	to := "the checks of the pull request"
	switch m {
	case pull:
		p, to = ofPull(r, packages, files), "the run after the merge"
	case light:
		p, to = ofLight(r, packages, files), "the merge train"
	default:
		p = selection(r, packages, files, m == session)
	}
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
	if p.siteWhy == "" {
		fmt.Fprintln(stderr, "select: leaves out site/: no file of it or of its sources changed")
	} else {
		fmt.Fprintf(stderr, "select: runs tests and build of site/: %s\n", p.siteWhy)
	}
	fmt.Fprint(stdout, p.lines())
	for _, folder := range sorted(p.tests) {
		fmt.Fprintf(stderr, "select: tests ./%s: %s\n", folder, p.tests[folder])
	}
	for _, folder := range sorted(p.only) {
		names := sorted(p.only[folder].run)
		fmt.Fprintf(stderr, "select: tests of ./%s only %s: %s\n", folder, strings.Join(names, ", "), p.only[folder].why)
		fmt.Fprintf(stderr, "select: leaves to %s every other test of ./%s: %s\n", to, folder, p.only[folder].why)
	}
	for _, folder := range sorted(p.left) {
		fmt.Fprintf(stderr, "select: leaves to %s ./%s: %s\n", to, folder, p.left[folder])
	}
	for _, folder := range sorted(p.skip) {
		for _, name := range sorted(p.skip[folder]) {
			fmt.Fprintf(stderr, "select: leaves to %s %s of ./%s: %s\n", to, name, folder, p.skip[folder][name])
		}
	}
	if m == full {
		// What this run tests for the first time.
		of := ofPull(r, packages, files)
		for _, folder := range slices.Sorted(slices.Values(append(sorted(of.left), sorted(of.only)...))) {
			fmt.Fprintf(stderr, "select: ./%s was left out of the pull request, in whole or in part\n", folder)
		}
	}
	for _, folder := range sorted(packages) {
		if p.tests[folder] == "" && p.only[folder] == nil && p.left[folder] == "" {
			fmt.Fprintf(stderr, "select: leaves out ./%s: no changed file reaches it\n", folder)
		}
	}
}

func main() {
	repo := flag.String("repo", ".", "the repository")
	rulesFile := flag.String("rules", "scripts/changed-paths.json", "the rules")
	base := flag.String("base", "", "the commit to compare with, by default the merge base with origin/release/next")
	m := full
	flag.BoolFunc("local", "select for the gate of a session, and leave the rest to the checks", func(string) error { m = session; return nil })
	flag.BoolFunc("pull", "select for a pull request, and leave the containers to the run after the merge", func(string) error { m = pull; return nil })
	flag.BoolFunc("light", "select for the light check, and leave containers and the database to the merge train", func(string) error { m = light; return nil })
	branch := flag.String("step", "", "say which step of CI a pull request of this branch gets: light or gate")
	flag.Parse()
	if *branch != "" {
		step(*repo, *rulesFile, *base, *branch, os.Stdout, os.Stderr)
		return
	}
	run(*repo, *rulesFile, *base, m, os.Stdout, os.Stderr)
}
