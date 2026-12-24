package report

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// topItems is the number of items linked for a kind.
const topItems = 3

// Findings are what the reviews of the period found. A finding is repeated when
// the review of the item before, also one before the period, had one with the
// same path and kind; a finding without a path or of kind unknown is always
// new.
type Findings struct {
	// Kinds are those found in the period, in the order of the protocol, unknown
	// last.
	Kinds []KindFindings `json:"kinds"`
	// List is every finding of the period, after ListFindings only.
	List []Finding `json:"list,omitzero"`

	found []Finding
}

// KindFindings are the figures of one kind.
type KindFindings struct {
	Kind protocol.FindingKind `json:"kind"`
	// Findings counts the new ones, Repeated the others.
	Findings int `json:"findings"`
	Repeated int `json:"repeated"`
	// Items are those with a finding of the kind, new or repeated.
	Items int `json:"items"`
	// PerMergedItem is the new findings in the period of the items merged in
	// it, divided by their number; nil when none was merged.
	PerMergedItem *float64 `json:"findings_per_merged_item"`
	// TopItems are the items with the most new findings.
	TopItems []ItemFindings `json:"top_items"`
}

// ItemFindings is the number of new findings of one item.
type ItemFindings struct {
	Repo     string `json:"repo"`
	Number   int    `json:"number"`
	Findings int    `json:"findings"`
	URL      string `json:"url"`
}

// Finding is one finding of one review.
type Finding struct {
	Time   time.Time `json:"time"`
	Repo   string    `json:"repo"`
	Number int       `json:"number"`
	// Pull is 0 when the log names no pull request.
	Pull     int                  `json:"pull"`
	Commit   string               `json:"commit"`
	Kind     protocol.FindingKind `json:"kind"`
	Path     string               `json:"path,omitempty"`
	Line     int                  `json:"line,omitempty"`
	Text     string               `json:"text"`
	Repeated bool                 `json:"repeated"`
	// ID names the finding by the position of the result of its review and its
	// place in it, from 1. Only the input of a learn task shows it.
	ID string `json:"-"`
}

// KindDifference is how a kind changed from one period to the other.
type KindDifference struct {
	Kind protocol.FindingKind `json:"kind"`
	// PerMergedItem is nil when either period lacks the figure.
	PerMergedItem *float64 `json:"findings_per_merged_item"`
}

// ListFindings adds every finding to the report.
func (r *Report) ListFindings() { r.Findings.List = r.Findings.found }

// place is what makes a finding the same as one of the review before.
type place struct {
	path string
	kind protocol.FindingKind
}

// kindOrder are the kinds in the order they are shown.
func kindOrder() []protocol.FindingKind {
	return append(slices.Clone(protocol.FindingKinds), protocol.KindUnknown)
}

// buildFindings follows the reviews of each item through its events, in order.
func buildFindings(evs []store.ReviewEvent, period span, items []Item) (Findings, error) {
	merged := map[store.ItemRef]bool{}
	for _, i := range items {
		if (i.Outcome == Merged || i.Outcome == MergedByHand) && i.inPeriod {
			merged[store.ItemRef{Repo: i.Repo, Number: i.Number}] = true
		}
	}
	pulls := map[store.ItemRef]int{}
	before := map[store.ItemRef]map[place]bool{}
	found := []Finding{}
	for _, ev := range evs {
		ref := *ev.Item
		var p struct {
			Pull   int             `json:"pull"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return Findings{}, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		if ev.Type != store.EventJobResult {
			if p.Pull > 0 {
				pulls[ref] = p.Pull
			}
			continue
		}
		// Evidence may have any shape; it is not read.
		var result struct {
			Number   int                `json:"number"`
			Verdict  *string            `json:"verdict"`
			Commit   string             `json:"commit"`
			Findings []protocol.Finding `json:"findings"`
		}
		err := json.Unmarshal(p.Result, &result)
		if ev.Role == flow.RoleImplement {
			// A result the flow could not read names no pull request.
			if err == nil && result.Number > 0 {
				pulls[ref] = result.Number
			}
			continue
		}
		if err != nil {
			return Findings{}, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		if result.Verdict == nil {
			continue
		}
		round := map[place]bool{}
		for i, f := range result.Findings {
			at := place{f.Path, f.Kind.Counted()}
			round[at] = true
			if ev.Time.Before(period.from) {
				continue
			}
			found = append(found, Finding{
				Time: ev.Time.UTC(), Repo: ref.Repo, Number: ref.Number, Pull: pulls[ref], Commit: result.Commit,
				Kind: at.kind, Path: f.Path, Line: f.Line, Text: f.Text,
				Repeated: at.path != "" && at.kind != protocol.KindUnknown && before[ref][at],
				ID:       fmt.Sprintf("%d.%d", ev.Position, i+1),
			})
		}
		before[ref] = round
	}

	out := Findings{Kinds: []KindFindings{}, found: found}
	for _, kind := range kindOrder() {
		k := KindFindings{Kind: kind, TopItems: []ItemFindings{}}
		byItem := map[store.ItemRef]int{}
		ofMerged := 0
		for _, f := range found {
			if f.Kind != kind {
				continue
			}
			ref := store.ItemRef{Repo: f.Repo, Number: f.Number}
			if f.Repeated {
				k.Repeated++
				byItem[ref] += 0
				continue
			}
			k.Findings++
			byItem[ref]++
			if merged[ref] {
				ofMerged++
			}
		}
		if len(byItem) == 0 {
			continue
		}
		k.Items = len(byItem)
		if len(merged) > 0 {
			per := float64(ofMerged) / float64(len(merged))
			k.PerMergedItem = &per
		}
		for ref, n := range byItem {
			if n > 0 {
				k.TopItems = append(k.TopItems, ItemFindings{
					Repo: ref.Repo, Number: ref.Number, Findings: n, URL: link(ref.Repo, "issues", ref.Number),
				})
			}
		}
		slices.SortFunc(k.TopItems, func(a, b ItemFindings) int {
			return cmp.Or(cmp.Compare(b.Findings, a.Findings), cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Number, b.Number))
		})
		k.TopItems = k.TopItems[:min(len(k.TopItems), topItems)]
		out.Kinds = append(out.Kinds, k)
	}
	return out, nil
}

// kindOf returns the figures of a kind in a period. In a known period, one that
// was not found has none, and none per merged item when something was merged.
func (s Side) kindOf(kind protocol.FindingKind) (KindFindings, bool) {
	if s.Findings == nil {
		return KindFindings{}, false
	}
	for _, k := range s.Findings {
		if k.Kind == kind {
			return k, true
		}
	}
	out := KindFindings{Kind: kind}
	if s.Merged != nil && *s.Merged > 0 {
		out.PerMergedItem = new(float64)
	}
	return out, true
}

// findingDifferences compares the kinds of either period.
func findingDifferences(before, after Side) []KindDifference {
	out := []KindDifference{}
	for _, kind := range kindOrder() {
		in := func(k KindFindings) bool { return k.Kind == kind }
		if !slices.ContainsFunc(before.Findings, in) && !slices.ContainsFunc(after.Findings, in) {
			continue
		}
		b, _ := before.kindOf(kind)
		a, _ := after.kindOf(kind)
		out = append(out, KindDifference{Kind: kind, PerMergedItem: less(a.PerMergedItem, b.PerMergedItem)})
	}
	return out
}

func link(repo, what string, number int) string {
	return "https://github.com/" + repo + "/" + what + "/" + strconv.Itoa(number)
}

// linked lists the items with their number of findings.
func linked(items []ItemFindings) string {
	parts := make([]string, len(items))
	for i, item := range items {
		parts[i] = fmt.Sprintf("[%s#%d](%s) (%d)", item.Repo, item.Number, item.URL, item.Findings)
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

// markdown writes the figures by kind, and the list when it was asked for.
func (f Findings) markdown(b *strings.Builder) {
	if len(f.Kinds) > 0 {
		b.WriteString("\n### Review findings by kind\n\n" +
			"| Kind | Findings | Repeated | Items | Per merged item | Most findings |\n| :-- | --: | --: | --: | --: | :-- |\n")
		for _, k := range f.Kinds {
			fmt.Fprintf(b, "| %s | %d | %d | %d | %s | %s |\n",
				k.Kind, k.Findings, k.Repeated, k.Items, ratio(k.PerMergedItem), linked(k.TopItems))
		}
	}
	if f.List != nil {
		b.WriteString("\n### Findings\n")
		listMarkdown(b, f.List, false)
	}
}

func (c Comparison) findingsMarkdown(b *strings.Builder) {
	if len(c.FindingDifferences) > 0 {
		b.WriteString("\n### Review findings by kind\n\n" +
			"| Kind | Per merged item before | After | Difference | Findings before | After | Repeated before | After | Items before | After |\n" +
			"| :-- | --: | --: | --: | --: | --: | --: | --: | --: | --: |\n")
		number := func(f *float64) string { return fmt.Sprintf("%.2f", *f) }
		for _, d := range c.FindingDifferences {
			x, xKnown := c.Before.kindOf(d.Kind)
			y, yKnown := c.After.kindOf(d.Kind)
			count := func(n int, ok bool) string {
				if !ok {
					return unknown
				}
				return strconv.Itoa(n)
			}
			fmt.Fprintf(b, "| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n", d.Kind,
				known(x.PerMergedItem, number), known(y.PerMergedItem, number), signed(d.PerMergedItem, number),
				count(x.Findings, xKnown), count(y.Findings, yKnown), count(x.Repeated, xKnown), count(y.Repeated, yKnown),
				count(x.Items, xKnown), count(y.Items, yKnown))
		}
		b.WriteString("\n| Kind | Most findings before | Most findings after |\n| :-- | :-- | :-- |\n")
		for _, d := range c.FindingDifferences {
			x, _ := c.Before.kindOf(d.Kind)
			y, _ := c.After.kindOf(d.Kind)
			fmt.Fprintf(b, "| %s | %s | %s |\n", d.Kind, linked(x.TopItems), linked(y.TopItems))
		}
	}
	for _, side := range []struct {
		name string
		list []Finding
	}{{"before", c.Before.FindingList}, {"after", c.After.FindingList}} {
		if side.list != nil {
			fmt.Fprintf(b, "\n### Findings %s\n", side.name)
			listMarkdown(b, side.list, false)
		}
	}
}

func listMarkdown(b *strings.Builder, list []Finding, ids bool) {
	if len(list) == 0 {
		b.WriteString("\nNone.\n")
		return
	}
	listHead(b, ids)
	for _, f := range list {
		listRow(b, f, ids)
	}
}

func listHead(b *strings.Builder, ids bool) {
	head, rule := "| Item |", "| :-- |"
	if ids {
		head, rule = "| Finding | Item |", "| :-- | :-- |"
	}
	b.WriteString("\n" + head + " Pull request | Commit | Kind | Repeated | Path | Text |\n" + rule + " :-- | :-- | :-- | :-- | :-- | :-- |\n")
}

func listRow(b *strings.Builder, f Finding, ids bool) {
	pull, repeated, path := unknown, "no", "-"
	if f.Pull > 0 {
		pull = fmt.Sprintf("[#%d](%s)", f.Pull, link(f.Repo, "pull", f.Pull))
	}
	if f.Repeated {
		repeated = "yes"
	}
	if f.Path != "" {
		path = f.Path
		if f.Line > 0 {
			path += ":" + strconv.Itoa(f.Line)
		}
	}
	if ids {
		fmt.Fprintf(b, "| %s ", f.ID)
	}
	fmt.Fprintf(b, "| [%s#%d](%s) | %s | %s | %s | %s | %s | %s |\n", f.Repo, f.Number, link(f.Repo, "issues", f.Number),
		pull, printable(f.Commit), f.Kind, repeated, printable(path), printable(f.Text))
}

// The most characters of a text and of a path in the input of a learn task, so
// that one finding cannot take the room of all others.
const (
	learnInputText = 2000
	learnInputPath = 300
)

// LearnInput writes the findings by kind and the latest of them, each with its
// ID: at most limit findings in at most size characters. The oldest are left
// out first, and their number is said.
func (f Findings) LearnInput(limit, size int) string {
	var figures strings.Builder
	(Findings{Kinds: f.Kinds}).markdown(&figures)
	leftOut := func(n int) string { return fmt.Sprintf("\n%d earlier findings are left out.\n", n) }
	const title = "\n### Findings\n"
	var head strings.Builder
	listHead(&head, true)

	room := size - utf8.RuneCountInString(figures.String()+leftOut(len(f.found))+title+head.String())
	var rows []string
	for i := len(f.found) - 1; i >= 0 && len(rows) < limit; i-- {
		finding := f.found[i]
		finding.Text = shortened(finding.Text, learnInputText)
		finding.Path = shortened(finding.Path, learnInputPath)
		var row strings.Builder
		listRow(&row, finding, true)
		if room -= utf8.RuneCountInString(row.String()); room < 0 {
			break
		}
		rows = append(rows, row.String())
	}
	slices.Reverse(rows)

	var b strings.Builder
	b.WriteString(figures.String())
	if n := len(f.found) - len(rows); n > 0 {
		b.WriteString(leftOut(n))
	}
	b.WriteString(title)
	if len(f.found) == 0 {
		b.WriteString("\nNone.\n")
		return b.String()
	}
	b.WriteString(head.String())
	b.WriteString(strings.Join(rows, ""))
	return b.String()
}

// shortened keeps at most n characters of a text and says that it was cut.
func shortened(text string, n int) string {
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	return string(runes[:n]) + " [cut]"
}

// printable keeps a text of a session on one line of a table, without control
// and invisible characters and without HTML.
func printable(text string) string {
	text = strings.Map(func(r rune) rune {
		if !unicode.IsSpace(r) && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return -1
		}
		return r
	}, text)
	return strings.ReplaceAll(cell(text), "<", "&lt;")
}
