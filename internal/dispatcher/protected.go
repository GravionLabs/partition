// The protected paths of ADR 0009. The list is turned around: what is open is
// named, and every other path is protected.

package dispatcher

import (
	"path"
	"strings"
)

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
