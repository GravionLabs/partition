package report

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// CommandTime is how long the shell commands of the sessions of a role ran,
// or the difference of two periods. A figure that is not known is nil, never
// zero.
type CommandTime struct {
	Role string `json:"role"`
	// Sessions are those that reported the time of their commands, Without
	// those that did not; the means and the share are of Sessions only.
	Sessions *int     `json:"sessions"`
	Without  *int     `json:"sessions_without_command_time"`
	Duration *Seconds `json:"mean_duration_seconds"`
	Command  *Seconds `json:"mean_command_seconds"`
	// Share is that of the command time in the duration, between 0 and 1.
	Share *float64 `json:"command_share"`
}

// commandTimes are the figures of the ended sessions, by role.
func commandTimes(sessions []itemSession) []CommandTime {
	type sum struct {
		sessions, without int
		duration, command time.Duration
	}
	sums := map[string]*sum{}
	seen := map[string]bool{}
	for _, s := range sessions {
		r := sums[s.Role]
		if r == nil {
			r = &sum{}
			sums[s.Role], seen[s.Role] = r, true
		}
		u := s.Usage
		if u == nil || u.CommandMS == nil || u.DurationMS == nil {
			r.without++
			continue
		}
		r.sessions++
		r.duration += time.Duration(*u.DurationMS) * time.Millisecond
		r.command += time.Duration(*u.CommandMS) * time.Millisecond
	}
	out := []CommandTime{}
	for _, role := range rolesOf(seen) {
		r := sums[role]
		c := CommandTime{Role: role, Sessions: &r.sessions, Without: &r.without}
		if r.sessions > 0 {
			duration := Seconds(r.duration / time.Duration(r.sessions))
			command := Seconds(r.command / time.Duration(r.sessions))
			c.Duration, c.Command = &duration, &command
		}
		if r.duration > 0 {
			share := float64(r.command) / float64(r.duration)
			c.Share = &share
		}
		out = append(out, c)
	}
	return out
}

// rolesOf are the seen roles in the order of partRoles.
func rolesOf(seen map[string]bool) []string {
	return slices.DeleteFunc(partRoles(seen), func(role string) bool { return !seen[role] })
}

// commandMarkdown writes the table of the command time, when a session ended.
func (r Report) commandMarkdown(b *strings.Builder) {
	if len(r.CommandTime) == 0 {
		return
	}
	b.WriteString("\n| Command time, per role | Sessions that reported it | Mean duration | Mean command time |" +
		" Share of the duration | Sessions that did not |\n| :-- | --: | --: | --: | --: | --: |\n")
	duration := func(s *Seconds) string { return length(*s) }
	share := func(f *float64) string { return shareOf(*f) }
	for _, c := range r.CommandTime {
		fmt.Fprintf(b, "| %s | %d | %s | %s | %s | %d |\n", cell(c.Role), *c.Sessions,
			known(c.Duration, duration), known(c.Command, duration), known(c.Share, share), *c.Without)
	}
}

// compareCommandTimes gives both periods the same roles and adds their
// differences. A role a known period lacks had no session there.
func (c *Comparison) compareCommandTimes() {
	sides := []*Side{&c.Before, &c.After}
	seen := map[string]bool{}
	for _, s := range sides {
		for _, t := range s.CommandTime {
			seen[t.Role] = true
		}
	}
	roles := rolesOf(seen)
	byRole := [2]map[string]CommandTime{{}, {}}
	for n, s := range sides {
		for _, t := range s.CommandTime {
			byRole[n][t.Role] = t
		}
		// A period without data: nothing is known of it.
		if s.CommandTime == nil {
			continue
		}
		s.CommandTime = []CommandTime{}
		for _, role := range roles {
			t, ok := byRole[n][role]
			if !ok {
				t = CommandTime{Role: role, Sessions: new(int), Without: new(int)}
				byRole[n][role] = t
			}
			s.CommandTime = append(s.CommandTime, t)
		}
	}
	c.Difference.CommandTime = []CommandTime{}
	for _, role := range roles {
		b, a := byRole[0][role], byRole[1][role]
		c.Difference.CommandTime = append(c.Difference.CommandTime, CommandTime{
			Role: role, Sessions: less(a.Sessions, b.Sessions), Without: less(a.Without, b.Without),
			Duration: less(a.Duration, b.Duration), Command: less(a.Command, b.Command), Share: less(a.Share, b.Share),
		})
	}
}

// commandMarkdown writes the table of the command time of both periods.
func (c Comparison) commandMarkdown(b *strings.Builder) {
	d := c.Difference.CommandTime
	if len(d) == 0 {
		return
	}
	of := func(s Side) map[string]CommandTime {
		out := map[string]CommandTime{}
		for _, t := range s.CommandTime {
			out[t.Role] = t
		}
		return out
	}
	before, after := of(c.Before), of(c.After)
	b.WriteString("\n| Command time, per role | Before | After | Difference |\n| :-- | --: | --: | --: |\n")
	row := func(name, before, after, difference string) {
		fmt.Fprintf(b, "| %s | %s | %s | %s |\n", name, before, after, difference)
	}
	count := func(n *int) string { return fmt.Sprint(*n) }
	duration := func(s *Seconds) string { return length(*s) }
	share := func(f *float64) string { return shareOf(*f) }
	points := func(f *float64) string { return fmt.Sprintf("%.1f points", 100**f) }
	for _, t := range d {
		x, y, role := before[t.Role], after[t.Role], cell(t.Role)
		row(role+": sessions that reported it", known(x.Sessions, count), known(y.Sessions, count), signed(t.Sessions, count))
		row(role+": sessions that did not", known(x.Without, count), known(y.Without, count), signed(t.Without, count))
		row(role+": mean duration", known(x.Duration, duration), known(y.Duration, duration), signed(t.Duration, duration))
		row(role+": mean command time", known(x.Command, duration), known(y.Command, duration), signed(t.Command, duration))
		row(role+": share of the duration", known(x.Share, share), known(y.Share, share), signed(t.Share, points))
	}
}
