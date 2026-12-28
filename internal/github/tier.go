package github

import (
	"regexp"

	"github.com/GravionLabs/partition/internal/protocol"
)

// tierLine is read like Level:, with a remark after the value.
var tierLine = regexp.MustCompile("(?m)^[ \t]*(?:[-*][ \t]+)?Tier:[ \t`]*(fast|standard|strong)(?:$|[\\s.,;:(`])")

// parseTier returns the tier of the Tier: line of an issue, outside code fences
// and HTML comments: standard without one, with a value that is none of the
// three, and with lines that name different ones.
func parseTier(body string) string {
	tier := ""
	for _, m := range tierLine.FindAllStringSubmatch(examples.ReplaceAllString(body, ""), -1) {
		if tier != "" && m[1] != tier {
			return protocol.TierStandard
		}
		tier = m[1]
	}
	if tier == "" {
		return protocol.TierStandard
	}
	return tier
}
