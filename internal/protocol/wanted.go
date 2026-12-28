package protocol

import (
	"strings"
	"unicode"
)

// The version a dispatcher asks its workers for. Only its number travels, never
// an address or a command: what is installed is the release of partition with
// that number.

// RefusedVersion is a version a worker was asked for and did not go on as, and
// why.
type RefusedVersion struct {
	Version string `json:"version"`
	Reason  string `json:"reason"`
}

// maxRefusal bounds the reason of a refused version, in characters.
const maxRefusal = 500

// NewRefusedVersion returns a refusal that the schema takes: the reason on one
// line and cut to its limit.
func NewRefusedVersion(version, reason string) *RefusedVersion {
	reason = strings.Join(strings.FieldsFunc(strings.ToValidUTF8(reason, "?"), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	if runes := []rune(reason); len(runes) > maxRefusal {
		reason = string(runes[:maxRefusal-1]) + "…"
	}
	return &RefusedVersion{Version: version, Reason: reason}
}
