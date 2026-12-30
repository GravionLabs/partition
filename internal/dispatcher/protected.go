// The protected paths of ADR 0009. The list of this repository names what stays
// with a person, and every other path is open. It is part of the binary.
// partition.yaml names the paths of other repositories, and may add to this list
// but take nothing from it. Neither is read from the head or the base of a pull
// request, so none widens what its own merge may change.

package dispatcher

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

// ownRepo is the repository the list of the binary is that of.
const ownRepo = events.OwnRepo

// protectedPaths are the folders and files of this repository no session changes
// without a person. A file that is moved out of it becomes open, so a test names
// each of them. ADR 0009 says what belongs here.
var protectedPaths = []string{
	// What decides about a merge: its checks, the required ones, the ready mark
	// and this list.
	"internal/dispatcher/protected.go", "internal/dispatcher/merge.go", "internal/dispatcher/fullgate.go", "internal/github/fullgate.go",
	"internal/dispatcher/releasemerge.go", "internal/flow/gates.go", "internal/flow/protectedpath.go",
	"internal/github/codehost.go", "internal/github/base.go",
	"internal/github/syncmerge.go", "internal/github/requiredchecks.go", "internal/github/ready.go",
	"internal/github/tracker.go", "internal/github/own.go", "internal/github/release.go", "internal/dispatcher/issuerelease.go",
	// The gate and CI.
	"scripts/verify.sh", "scripts/select", ".github",
	// Access: the sign-in, the tokens, the environment and the guard of a session.
	"internal/webauth", "internal/pinned", "web/src/app/auth",
	"internal/github/auth.go", "internal/github/sessiontoken.go", "internal/dispatcher/sessiontoken.go",
	"internal/worker/sessiontoken.go", "internal/worker/sessiontokengit.go",
	"internal/worker/environment.go", "internal/worker/guard.go", "internal/worker/sessiongit.go",
	// What runs on the machines.
	"deploy", "internal/update", "internal/store/migrations",
	// The dependencies; dependencyFile protects those of a new folder too.
	"go.mod", "go.sum", "tools/go.mod", "tools/go.sum", "web/package.json", "web/package-lock.json",
	"site/package.json", "site/package-lock.json",
	// The decisions of the owner.
	"docs/adr", "AGENTS.md", ".agents", ".claude",
}

// touchesNeeded says in the text of a proposal without a Touches: line what a
// change of a protected path needs.
const touchesNeeded = "A change of a protected path needs one before the dispatcher may merge it. In the repository of partition " +
	"these are what decides about a merge, the gate and CI, access, what runs on the machines, the dependencies and the decisions.\n"

// isTest reports whether a path is a test file.
func isTest(name string) bool {
	return strings.HasSuffix(name, ".spec.ts") || strings.HasSuffix(name, "_test.go")
}

// dependencyFile reports whether a path names foreign code, in any folder.
func dependencyFile(name string) bool {
	base := path.Base(name)
	return base == "go.mod" || base == "go.sum" || base == "package.json" || strings.HasSuffix(base, "-lock.json")
}

// maxProtectedNamed is how many paths a reason names.
const maxProtectedNamed = 10

// neverMergedPaths are those of this repository no Touches: line lets the
// dispatcher merge a change of: the workflow files, the ADRs that decide the
// list of protected paths, that list and the gate.
var neverMergedPaths = []string{".github/workflows/", "docs/adr/", "internal/dispatcher/protected.go", "scripts/verify.sh"}

func neverMerged(name string) bool { return covered(neverMergedPaths, name) }

// holdsProtected reports whether a path, a file or a directory, holds anything
// of the list of the binary or of listed.
func holdsProtected(name string, listed []string) bool {
	below := func(l string) bool { return covered([]string{name}, l) }
	return path.Clean(name) == "." || protectedPath(name) || covered(listed, name) ||
		slices.ContainsFunc(protectedPaths, below) || slices.ContainsFunc(listed, below)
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
// Touches: line does not let the dispatcher merge. gone are the files it takes
// away: a test file of any path is protected against that. own says that it is one of this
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
	never := ""
	if own {
		never = ", or the dispatcher never merges them"
	}
	return fmt.Sprintf("pull request #%d changes protected paths a person has to merge: %s; "+
		"the `Touches:` line of the accepted text does not cover them%s",
		number, namedPaths(files), never)
}

// namedPaths names the first of the paths for a reason.
func namedPaths(files []string) string {
	more := ""
	if n := len(files) - maxProtectedNamed; n > 0 {
		files, more = files[:maxProtectedNamed], fmt.Sprintf(" and %d more", n)
	}
	named := make([]string, len(files))
	for i, f := range files {
		named[i] = events.Code(f)
	}
	return strings.Join(named, ", ") + more
}

// ReleasedWorkflows returns the workflow files the paths of a Touches: line
// release, so that the dispatcher may merge a change of them once a person
// marked the text as ready: a file by its name, and every one by that of the
// folder .github/workflows/. A wider name, such as .github/, and a pattern
// release none, and neither does any line in the repository of partition.
func ReleasedWorkflows(repo string, touches []string) []string {
	if strings.EqualFold(repo, ownRepo) {
		return nil
	}
	var released []string
	for _, t := range touches {
		name := path.Clean(t)
		if name+"/" == workflowFolder {
			name = workflowFolder
		}
		if strings.HasPrefix(name, workflowFolder) && !strings.Contains(name, "*") && !slices.Contains(released, name) {
			released = append(released, name)
		}
	}
	return released
}

// unreleasedWorkflows are those of the changed workflow files the accepted text
// does not release for a merge by the dispatcher; all of them when no person
// released that text. The name outside of .github/workflows/ of a file that is
// renamed into or out of it has to be covered as a protected path is.
func unreleasedWorkflows(repo string, files []string, accepted *flow.ProtectedMerge) []string {
	if accepted == nil || !accepted.Released {
		return files
	}
	released := ReleasedWorkflows(repo, accepted.Touches)
	var left []string
	for _, f := range files {
		ok := slices.Contains(released, f) || slices.Contains(released, workflowFolder)
		if !strings.HasPrefix(f, workflowFolder) {
			ok = covered(accepted.Touches, f)
		}
		if !ok {
			left = append(left, f)
		}
	}
	return left
}

// workflowChanges says why a person has to merge a pull request that changes
// these files, which the accepted text does not release, and is empty when there
// is none.
func workflowChanges(repo string, number int, files []string) string {
	if len(files) == 0 {
		return ""
	}
	way := "the `Touches:` line of a text a person marks as ready can release them, by the name of each or as " + events.Code(workflowFolder)
	if strings.EqualFold(repo, ownRepo) {
		way = "the dispatcher never merges them in the repository of partition"
	}
	return fmt.Sprintf("pull request #%d changes %s; workflows run with the secrets of the repository, so a person has to merge it; %s",
		number, namedPaths(files), way)
}

// protectedPath reports whether no session changes a file of this repository
// without a person. A test file is open also in a protected folder, but not in
// one the dispatcher never merges a change of.
func protectedPath(name string) bool {
	clean := path.Clean(name)
	if isTest(clean) && !neverMerged(clean) {
		return false
	}
	return covered(protectedPaths, clean) || dependencyFile(clean)
}
