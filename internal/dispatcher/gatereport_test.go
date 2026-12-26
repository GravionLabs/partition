package dispatcher

import (
	"slices"
	"strings"
	"testing"
)

func TestGateReport(t *testing.T) {
	t.Parallel()
	const head = "## Result of the gate\n"
	failed := head + "`scripts/verify.sh`: failed (exit status 1)\n"
	block := func(lines int, text string) string {
		return "```\n" + strings.Repeat(text+"\n", lines) + "```\n"
	}
	const (
		noHeading = `its body has no heading "Result of the gate"`
		noResult  = "its body does not say whether the gate passed or failed"
		noOutput  = "its body shows no output of the gate that failed"
		tooLong   = "the output of the gate in its body is not shortened to 50 lines and 4000 characters"
	)
	for name, c := range map[string]struct {
		body, result string
		problems     []string
	}{
		"passed":                   {head + "`scripts/verify.sh`: passed\n", gatePassed, nil},
		"CRLF and another case":    {"### result of the gate ##\r\n\r\n`npm run test:failed`: **Passed**\r\n", gatePassed, nil},
		"passed in backticks":      {head + "`scripts/verify.sh`: `passed`\n", gatePassed, nil},
		"failed in backticks":      {head + "`scripts/verify.sh`: `failed` (exit status 1)\n" + block(1, "boom"), gateFailed, nil},
		"negated in backticks":     {head + "`x`: not `passed`\n", "", []string{noResult}},
		"failed":                   {failed + block(maxGateOutputLines, "boom"), gateFailed, nil},
		"a heading in the output":  {failed + "~~~~\n## ok\n```\nx\n```\n~~~~\n## Next\n", gateFailed, nil},
		"an empty body":            {"", "", []string{noHeading}},
		"the heading in a block":   {"```\n" + head + "`x`: passed\n```\n", "", []string{noHeading}},
		"an empty section":         {head + "\n## Next\n`x`: passed\n", "", []string{noResult}},
		"neither":                  {head + "`x`: not run\n`x`: passed\n", "", []string{noResult}},
		"negated":                  {head + "`x`: not passed\n", "", []string{noResult}},
		"no output":                {failed + "\n## Next\n" + block(1, "boom"), gateFailed, []string{noOutput}},
		"an empty block":           {failed + block(1, ""), gateFailed, []string{noOutput}},
		"too many lines":           {failed + block(maxGateOutputLines+1, "boom"), gateFailed, []string{tooLong}},
		"too many in two blocks":   {failed + block(30, "a") + block(30, "b"), gateFailed, []string{tooLong}},
		"too many characters":      {failed + block(1, strings.Repeat("x", maxGateOutputChars+1)), gateFailed, []string{tooLong}},
		"as many characters as ok": {failed + block(1, strings.Repeat("é", maxGateOutputChars)), gateFailed, nil},
		"the first section counts": {head + "`x`: passed\n" + failed, gatePassed, nil},
	} {
		result, problems := gateReport(c.body)
		if result != c.result || !slices.Equal(problems, c.problems) {
			t.Errorf("%s: %q, %q", name, result, problems)
		}
	}
}
