// The protected paths of ADR 0009. The list is turned around: what is open is
// named, and every other path is protected. It is part of the binary and read
// neither from the head nor from the base of a pull request, so none widens it
// for its own merge.

package dispatcher

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
)

// ownRepo is the repository the list is that of.
const ownRepo = "GravionLabs/partition"

// maxProtectedNamed is how many paths a reason names.
const maxProtectedNamed = 10

// neverMerged reports whether no Touches: line lets the dispatcher merge a
// change of the path: a workflow file, the list of protected paths with the
// ADRs that decide it, and the gate.
func neverMerged(name string) bool {
	clean := path.Clean(name)
	return strings.HasPrefix(clean, ".github/workflows/") || clean == "docs/adr" || strings.HasPrefix(clean, "docs/adr/") ||
		clean == "internal/dispatcher/protected.go" || clean == "scripts/verify.sh"
}

// covered reports whether the Touches: line names the file or a directory above
// it. A name of the whole repository, such as ".", covers nothing.
func covered(touches []string, name string) bool {
	clean := path.Clean(name)
	return slices.ContainsFunc(touches, func(t string) bool {
		t = path.Clean(t)
		return t != "." && t != "/" && (clean == t || strings.HasPrefix(clean, t+"/"))
	})
}

// protectedChanges says why a person has to merge a pull request of this
// repository that touches these paths, and is empty when none has to.
func protectedChanges(number int, files, touches []string) string {
	var found []string
	for _, f := range files {
		if protectedPath(f) && (neverMerged(f) || !covered(touches, f)) && !slices.Contains(found, events.Code(f)) {
			found = append(found, events.Code(f))
		}
	}
	if len(found) == 0 {
		return ""
	}
	more := ""
	if n := len(found) - maxProtectedNamed; n > 0 {
		found, more = found[:maxProtectedNamed], fmt.Sprintf(" and %d more", n)
	}
	return fmt.Sprintf("pull request #%d changes protected paths a person has to merge: %s%s; "+
		"the `Touches:` line of the accepted text does not cover them, or the dispatcher never merges them",
		number, strings.Join(found, ", "), more)
}

// protectedPath reports whether a path of this repository, a file or a
// directory, holds anything no session changes without a person.
func protectedPath(name string) bool {
	clean := path.Clean(name)
	switch {
	case strings.HasSuffix(clean, "_test.go"):
		return true
	case strings.HasPrefix(clean, "site/src/content/") || clean == "site/src/content":
		return false
	case clean == "docs/adr" || strings.HasPrefix(clean, "docs/adr/"):
		return true
	case strings.HasPrefix(clean, "docs/"):
		// A directory below docs/ holds no ADR; docs/ itself does.
		return false
	}
	return true
}
