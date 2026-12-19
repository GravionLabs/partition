package worker

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// unknownReset is how long an account counts as at its limit when the message
// gives no time that can be read.
const unknownReset = time.Hour

var (
	// Claude AI usage limit reached|1734567890
	limitEpoch = regexp.MustCompile(`(?i)limit reached\|(\d{9,11})`)
	// You've hit your session limit · resets 3pm (Europe/Zurich)
	// You've hit your weekly limit · resets Dec 22, 5:30pm (UTC)
	limitText  = regexp.MustCompile(`(?i)(you['’]ve (hit|reached) your [a-z0-9 -]*limit|(usage|session|weekly|5-hour) limit reached)`)
	limitReset = regexp.MustCompile(`(?i)resets (?:at )?(?:([a-z]{3}) (\d{1,2})(?:,| at)? )?(\d{1,2})(?::(\d{2}))?\s?(am|pm)(?: \(([A-Za-z_/+-]+)\))?`)
)

// parseLimit reads the limit message of claude: whether text is one and when
// the limit ends.
func parseLimit(text string, now time.Time) (time.Time, bool) {
	if m := limitEpoch.FindStringSubmatch(text); m != nil {
		seconds, err := strconv.ParseInt(m[1], 10, 64)
		if err == nil {
			return time.Unix(seconds, 0).UTC(), true
		}
	}
	if !limitText.MatchString(text) {
		return time.Time{}, false
	}
	m := limitReset.FindStringSubmatch(text)
	if m == nil {
		return now.Add(unknownReset), true
	}
	location := now.Location()
	if m[6] != "" {
		if l, err := time.LoadLocation(m[6]); err == nil {
			location = l
		}
	}
	hour, _ := strconv.Atoi(m[3])
	minute, _ := strconv.Atoi(m[4])
	hour %= 12
	if strings.EqualFold(m[5], "pm") {
		hour += 12
	}
	local := now.In(location)
	reset := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, location)
	if m[1] == "" {
		if !reset.After(now) {
			reset = reset.AddDate(0, 0, 1)
		}
		return reset.UTC(), true
	}
	month, err := time.Parse("Jan", strings.ToUpper(m[1][:1])+strings.ToLower(m[1][1:]))
	if err != nil {
		return now.Add(unknownReset), true
	}
	day, _ := strconv.Atoi(m[2])
	reset = time.Date(local.Year(), month.Month(), day, hour, minute, 0, 0, location)
	if !reset.After(now) {
		reset = reset.AddDate(1, 0, 0)
	}
	return reset.UTC(), true
}
