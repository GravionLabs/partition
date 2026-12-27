// The protected paths of ADR 0009. The list of this repository is turned
// around: what is open is named, and every other path is protected. It is part
// of the binary. partition.yaml names the paths of other repositories, and may
// add to this list but take nothing from it. Neither is read from the head or
// the base of a pull request, so none widens what its own merge may change.

package dispatcher

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
)

// ownRepo is the repository the list of the binary is that of.
const ownRepo = "GravionLabs/partition"

// openPaths names in the text of a proposal what protectedPath leaves open.
const openPaths = "`docs/`, `site/src/content/`, `site/tests/`, `site/public/`, `GLOSSARY.md`, most of `web/src/` and the entries of `scripts/filesize/longer/`"

// entriesPath holds an entry for each long file and function, which nearly
// every change of the code touches. The limits and the rule are beside it, in
// scripts/filesize/, and stay protected.
const entriesPath = "scripts/filesize/longer"

// openedPaths are open beside those of protectedPath: the entries, and what of
// the site neither builds it nor names a dependency.
var openedPaths = []string{
	entriesPath,
	"site/.gitignore", "site/public", "site/tests",
}

// isTest reports whether a path is a test file.
func isTest(name string) bool {
	return strings.HasSuffix(name, ".spec.ts") || strings.HasSuffix(name, "_test.go")
}

// closedInWeb are the paths of web/src/ that stay protected: the sign-in, the
// calls to the dispatcher, what starts the app and what its tests stand on.
var closedInWeb = []string{
	"web/src/app/auth", "web/src/app/data/api.ts", "web/src/main.ts", "web/src/app/app.config.ts", "web/src/testing",
}

// maxProtectedNamed is how many paths a reason names.
const maxProtectedNamed = 10

// neverMergedPaths are those no Touches: line and no permission lets the
// dispatcher merge a change of: the workflow files, the ADRs that decide the
// list of protected paths, that list, the gate and the templates, whose workflow
// files every product made from them runs (ADR 0019).
var neverMergedPaths = []string{".github/workflows/", "docs/adr/", "internal/dispatcher/protected.go", "scripts/verify.sh", "templates/"}

func neverMerged(name string) bool { return covered(neverMergedPaths, name) }

// holdsProtected reports whether a path, a file or a directory, holds anything
// of the list of the binary or of listed.
func holdsProtected(name string, listed []string) bool {
	return protectedPath(name) || covered(listed, name) ||
		slices.ContainsFunc(listed, func(l string) bool { return covered([]string{name}, l) })
}

// covered reports whether the paths, of a Touches: line or a list, name the file or a directory above
// it. A name of the whole repository, such as ".", covers nothing.
func covered(touches []string, name string) bool {
	clean := path.Clean(name)
	return slices.ContainsFunc(touches, func(t string) bool {
		t = path.Clean(t)
		return t != "." && t != "/" && (clean == t || strings.HasPrefix(clean, t+"/"))
	})
}

// protectedFiles are the paths of a pull request that are protected and that the
// Touches: line does not let the dispatcher merge. gone are those of them it takes
// away: a test file of an open path is protected against that. own says that it is one of this
// repository, for which the list of the binary holds; listed are the paths the
// configuration protects.
func protectedFiles(files, gone, touches []string, own bool, listed []string) []string {
	var found []string
	for _, f := range files {
		builtin := own && (protectedPath(f) || isTest(f) && slices.Contains(gone, f)) && (neverMerged(f) || !covered(touches, f))
		if (builtin || covered(listed, f) && !covered(touches, f)) && !slices.Contains(found, f) {
			found = append(found, f)
		}
	}
	return found
}

// protectedChanges says why a person has to merge a pull request that changes
// these protected paths, and is empty when there is none.
func protectedChanges(number int, files []string, own bool) string {
	if len(files) == 0 {
		return ""
	}
	var found []string
	for _, f := range files {
		found = append(found, events.Code(f))
	}
	more := ""
	if n := len(found) - maxProtectedNamed; n > 0 {
		found, more = found[:maxProtectedNamed], fmt.Sprintf(" and %d more", n)
	}
	never := ""
	if own {
		never = ", or the dispatcher never merges them"
	}
	return fmt.Sprintf("pull request #%d changes protected paths a person has to merge: %s%s; "+
		"the `Touches:` line of the accepted text does not cover them%s",
		number, strings.Join(found, ", "), more, never)
}

// protectedPath reports whether a path of this repository, a file or a
// directory, holds anything no session changes without a person.
func protectedPath(name string) bool {
	clean := path.Clean(name)
	switch {
	case covered(openedPaths, clean):
		// An entry is no source: Go among them would run in the gate.
		return strings.HasSuffix(clean, ".go") && covered([]string{entriesPath}, clean)
	case strings.HasSuffix(clean, "_test.go"):
		return true
	case strings.HasPrefix(clean, "site/src/content/") || clean == "site/src/content":
		return false
	case clean == "docs/adr" || strings.HasPrefix(clean, "docs/adr/"):
		return true
	case strings.HasPrefix(clean, "docs/"):
		// A directory below docs/ holds no ADR; docs/ itself does.
		return false
	case strings.HasPrefix(clean, "web/src/"):
		// A directory above a closed path holds it.
		return slices.ContainsFunc(closedInWeb, func(c string) bool {
			return covered([]string{c}, clean) || covered([]string{clean}, c)
		})
	}
	return clean != "GLOSSARY.md"
}
