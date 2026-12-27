// The line by which the dispatcher finds an issue of a breakdown again.

package events

import (
	"fmt"
	"strings"
)

// BreakdownMark is the first line of an issue the dispatcher wrote for a
// breakdown of the Feature; the fingerprint tells its issues apart.
func BreakdownMark(repo string, feature int, fingerprint string) string {
	return fmt.Sprintf("<!-- partition:breakdown feature=%s#%d fingerprint=%s -->", strings.ToLower(repo), feature, fingerprint)
}
