package report

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
)

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02 15:04") }

// Markdown writes the report as tables for a finding in docs/research-log/.
func (r Report) Markdown(w io.Writer) error {
	var b strings.Builder
	fmt.Fprintf(&b, "Period: %s to %s UTC", stamp(r.Since), stamp(r.Until))
	if r.Repo != "" {
		fmt.Fprintf(&b, ", %s", r.Repo)
	}
	t := r.Totals
	if len(r.Targets) > 0 {
		b.WriteString("\n")
		targetsMarkdown(&b, r.Targets)
	}
	b.WriteString("\n\n| Figure | Value |\n| :-- | :-- |\n")
	for _, row := range [][2]string{
		{"Merged by partition", fmt.Sprint(t.Merged)},
		{"Merged by hand", fmt.Sprint(t.MergedByHand)},
		{"Merged with a permission for protected paths", fmt.Sprint(t.MergedByPermission)},
		{"Taken back in the period", fmt.Sprint(t.Reverted)},
		{"Self-released repairs of a red base", fmt.Sprint(t.SelfRepairs)},
		{"Self-released repairs merged", fmt.Sprint(t.SelfRepairsMerged)},
		{"Self-released repairs taken back", fmt.Sprint(t.SelfRepairsTakenBack)},
		{"Red base of the self-released repairs", length(t.SelfRepairRed)},
		{"Handed over in the period", fmt.Sprint(t.Handovers)},
		{"With a person at the end", fmt.Sprint(t.HandedOver)},
		{"Open at the end", fmt.Sprint(t.Open)},
		{"Median time from accepted to merged", optional(t.MedianLead)},
		{"Median time waited for start", optional(t.MedianWait)},
		{"Median time from start to merged", optional(t.MedianDelivery)},
		{"Session minutes per merged item", t.sessionMinutes()},
		{"Sessions", sessions(t.Sessions)},
		{"Stopped sessions", fmt.Sprint(t.Stopped)},
		{"Conflicts", fmt.Sprint(t.Conflicts)},
		{"Conflicts per merged item", ratio(t.ConflictsPerMerged)},
		{"Repair sessions", t.Repairs.String()},
		{"Lease losses", fmt.Sprint(t.LeaseLosses)},
		{"Double takes", fmt.Sprint(t.DoubleTakes)},
		{"Cost", t.Cost.String()},
		{"Idle, everything waiting", r.Idle.String()},
		{"Refused results of lost leases", count(r.RefusedLost)},
		{"From a GitHub event as read to the lease, median", r.EventToLease.figure(r.EventToLease.Median)},
		{"From a GitHub event as read to the lease, maximum", r.EventToLease.figure(r.EventToLease.Max)},
	} {
		fmt.Fprintf(&b, "| %s | %s |\n", row[0], row[1])
	}

	r.workersMarkdown(&b)
	r.mergeFiguresMarkdown(&b)
	t.partsMarkdown(&b)
	r.commandMarkdown(&b)

	b.WriteString("\n| Item | Outcome | Accepted to merged | Working | Waiting | Sessions | Review rounds | Conflicts | Cost |\n" +
		"| :-- | :-- | --: | --: | --: | :-- | --: | --: | --: |\n")
	for _, i := range r.Items {
		outcome := i.Outcome
		if outcome == Open {
			outcome = "open: " + i.Step
		}
		fmt.Fprintf(&b, "| %s#%d | %s | %s | %s | %s | %s | %d | %d | %s |\n", i.Repo, i.Number, cell(outcome), optional(i.Lead),
			length(i.Working), length(i.Waiting), sessions(i.Sessions), i.ReviewRounds, i.Conflicts, i.Cost)
	}

	if len(r.Bases) > 0 {
		b.WriteString("\n| Red base | Times | Red for | At the end |\n| :-- | --: | --: | :-- |\n")
		for _, k := range r.Bases {
			end := "green"
			if k.RedAtEnd {
				end = "red"
			}
			fmt.Fprintf(&b, "| %s | %d | %s | %s |\n", k.Repo, k.Times, length(k.Red), end)
		}
	}

	if len(r.Flaky) > 0 {
		b.WriteString("\n| Flaky check | Repository | Commits | Fix sessions on a head that passed unchanged |\n| :-- | :-- | --: | --: |\n")
		for _, k := range r.Flaky {
			fmt.Fprintf(&b, "| %s | %s | %d | %d |\n", cell(events.Code(k.Check)), k.Repo, len(k.Commits), k.FixSessions)
		}
	}

	if len(r.ConflictFiles) > 0 {
		b.WriteString("\n| Conflicting file | Repository | Sessions | Items |\n| :-- | :-- | --: | --: |\n")
		for _, k := range r.ConflictFiles {
			fmt.Fprintf(&b, "| %s | %s | %d | %d |\n", cell(events.Code(k.Path)), k.Repo, k.Sessions, k.Items)
		}
	}

	r.handedOverMarkdown(&b)
	if len(r.Tasks) > 0 {
		b.WriteString("\n| Tasks of kind | Sessions | Cost | Lease losses | Stopped sessions | Done | Failed | Dropped | Open |\n" +
			"| :-- | --: | --: | --: | --: | --: | --: | --: | --: |\n")
		for _, k := range r.Tasks {
			fmt.Fprintf(&b, "| %s | %d | %s | %d | %d | %d | %d | %d | %d |\n",
				cell(k.Kind), k.Sessions, k.Cost, k.LeaseLosses, k.Stopped, k.Done, k.Failed, k.Dropped, k.Open)
		}
	}
	r.Groups.markdown(&b)
	releaseFiguresMarkdown(&b, r.Releases, r.ReleaseFigures)
	releasesMarkdown(&b, r.Releases)
	r.Defects.markdown(&b)
	r.Findings.markdown(&b)
	r.Measured.markdown(&b)
	r.Complexity.markdown(&b)
	_, err := io.WriteString(w, b.String())
	return err
}

// handedOverMarkdown writes the table of the items a person has and why.
func (r Report) handedOverMarkdown(b *strings.Builder) {
	first := true
	for _, i := range r.Items {
		if i.Reason == "" || (i.handovers == 0 && i.Outcome != HandedOver) {
			continue
		}
		if first {
			b.WriteString("\n| Handed over | Reason |\n| :-- | :-- |\n")
			first = false
		}
		fmt.Fprintf(b, "| %s#%d | %s |\n", i.Repo, i.Number, cell(i.Reason))
	}
}

// String says how many repair sessions there were, how many gave the item back
// and what they cost.
func (r Repairs) String() string {
	if r.Sessions == 0 && r.GaveBack == 0 {
		return "0"
	}
	return fmt.Sprintf("%d, %d gave the item back, cost %s", r.Sessions, r.GaveBack, r.Cost)
}

// String shows what is known and says how many sessions are missing in it.
func (c Cost) String() string {
	switch {
	case c.USD == nil && c.Unknown == 0:
		return "-"
	case c.USD == nil:
		return "unknown"
	case c.Unknown == 0:
		return fmt.Sprintf("$%.2f", *c.USD)
	}
	return fmt.Sprintf("$%.2f and %d unknown", *c.USD, c.Unknown)
}

// cell keeps a text of a session or a person on one line of a table.
func cell(text string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(text), " "), "|", `\|`)
}

func ratio(f *float64) string {
	if f == nil {
		return "-"
	}
	return fmt.Sprintf("%.2f", *f)
}

func optional(s *Seconds) string {
	if s == nil {
		return "-"
	}
	return length(*s)
}

// length writes a duration as 1h05m, or 5m07s below an hour.
func length(s Seconds) string {
	d := time.Duration(s).Round(time.Second)
	if d >= time.Hour {
		d = d.Round(time.Minute)
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// sessions lists the sessions by role, those of the known roles first.
func sessions(byRole map[string]int) string {
	known := []string{flow.RoleImplement, flow.RoleReview, flow.RoleFix, flow.RoleRepair}
	roles := slices.Clone(known)
	for _, role := range slices.Sorted(maps.Keys(byRole)) {
		if !slices.Contains(known, role) {
			roles = append(roles, role)
		}
	}
	var parts []string
	for _, role := range roles {
		if n := byRole[role]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, cell(role)))
		}
	}
	if len(parts) == 0 {
		return "0"
	}
	return strings.Join(parts, ", ")
}

// workersMarkdown writes the table of the workers.
func (r Report) workersMarkdown(b *strings.Builder) {
	b.WriteString("\n| Worker | Sessions | Busy | Active | Parallel on average | Peak | Slots |\n| :-- | --: | --: | --: | --: | --: | --: |\n")
	for _, k := range r.Workers {
		fmt.Fprintf(b, "| %s | %d | %s | %s | %.1f | %d | %d |\n",
			cell(k.Worker), k.Sessions, length(k.Busy), length(k.Active), k.Average, k.Peak, k.Slots)
	}
}
