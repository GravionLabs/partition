package worker

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	codexLimitText = regexp.MustCompile(`(?i)(you['’]ve hit your usage limit|quota exceeded|out of credits|you hit your spend cap)`)
	// Try again at 3:45 PM.
	// or try again at Jan 5th, 2027 9:00 AM.
	codexLimitReset = regexp.MustCompile(`(?i)try again at (?:([a-z]{3}) (\d{1,2})(?:st|nd|rd|th), (\d{4}) )?(\d{1,2}):(\d{2}) ?(am|pm)`)
)

// parseCodexLimit reads the limit message of Codex: whether text is one and
// when the limit ends. Codex writes the time in the zone of the machine, with
// the date only when it is another day.
func parseCodexLimit(text string, now time.Time) (time.Time, bool) {
	if !codexLimitText.MatchString(text) {
		return time.Time{}, false
	}
	m := codexLimitReset.FindStringSubmatch(text)
	if m == nil {
		return now.Add(unknownReset), true
	}
	year, month, day := now.Date()
	if m[1] != "" {
		named, err := time.Parse("Jan", strings.ToUpper(m[1][:1])+strings.ToLower(m[1][1:]))
		if err != nil {
			return now.Add(unknownReset), true
		}
		month = named.Month()
		day, _ = strconv.Atoi(m[2])
		year, _ = strconv.Atoi(m[3])
	}
	hour, _ := strconv.Atoi(m[4])
	minute, _ := strconv.Atoi(m[5])
	hour %= 12
	if strings.EqualFold(m[6], "pm") {
		hour += 12
	}
	// The message leaves out the seconds, so the limit ends within that minute.
	reset := time.Date(year, month, day, hour, minute, 0, 0, now.Location()).Add(time.Minute)
	if !reset.After(now) {
		reset = now.Add(time.Minute)
	}
	return reset.UTC(), true
}
