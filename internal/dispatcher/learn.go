// The learn task (#152): what it is given, the check of the proposals it
// returns and the issues the dispatcher writes for them.

package dispatcher

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

// Events of the learn task, all of the dispatcher.
const (
	// EventRulesAccepted holds the proposals of a task that are kept.
	EventRulesAccepted = "rules.accepted"
	// EventRuleRefused records a proposal that is not kept, and why.
	EventRuleRefused = "rules.proposal_refused"
)

const (
	// learnSpan is the period without an earlier learn task that succeeded.
	learnSpan = 7 * 24 * time.Hour
	// learnItems is the least number of items a proposal rests on.
	learnItems = 3
	// learnFindings bounds the findings a session is given.
	learnFindings = 500
	// learnText is the length to which the text of a finding is cut in an issue.
	learnText = 300
)

// LearnSince returns the start of the period of a learn task without --since:
// the start of the last one of the repository that succeeded, else 7 days ago.
func LearnSince(ctx context.Context, s *store.Store, repo string, now time.Time) (time.Time, error) {
	runs, err := limitReadsOf(s).taskRuns(ctx, flow.KindLearn, repo, now)
	return learnSince(runs, now), err
}

// learnSince decides LearnSince from the learn tasks of the repository, the
// newest first.
func learnSince(runs []store.TaskRun, now time.Time) time.Time {
	if i := slices.IndexFunc(runs, func(r store.TaskRun) bool { return r.Step == flow.StepDone }); i >= 0 {
		return runs[i].Started
	}
	return now.Add(-learnSpan)
}

// learnLimits refuses the start of a learn task after a cost limit was passed,
// unless a person allows it, and a start by a rhythm while one of the
// repository runs.
func learnLimits(s *store.Store, allowCost, byRhythm bool, now time.Time) func(context.Context, store.Tx, string) error {
	return func(ctx context.Context, tx store.Tx, repo string) error {
		runs, week, err := taskRuns(ctx, s, tx, repo, flow.KindLearn, now)
		if err != nil {
			return err
		}
		// By hand, an open one is the task that is asked for again, unless the
		// cause names another: the store tells.
		if i := slices.IndexFunc(runs, func(r store.TaskRun) bool { return !taskEnded(r.Step) }); i >= 0 && byRhythm {
			return fmt.Errorf("%s still runs for %s", runs[i].Ref, repo)
		}
		if allowCost {
			return nil
		}
		return costPassed(ctx, s, flow.KindLearn, runs, week)
	}
}

// LearnInput is what the prompt of a learn task says at {input}: the findings
// of the period from since to now, as the report shows them and each with its
// ID, and the proposals of earlier learn tasks, in marked blocks.
func LearnInput(ctx context.Context, s *store.Store, repo string, since, now time.Time) (string, error) {
	repo, err := s.CanonicalRepo(ctx, repo)
	if err != nil {
		return "", err
	}
	current, err := report.Read(ctx, s, since, now, repo)
	if err != nil {
		return "", err
	}
	log, err := readProposalLog(ctx, s, repo)
	if err != nil {
		return "", err
	}
	var earlier []string
	for _, n := range slices.Sorted(maps.Keys(log.causes)) {
		state := "closed"
		if log.open[n] {
			state = "open"
		}
		earlier = append(earlier, fmt.Sprintf("- #%d, %s: %s", n, state, oneLine(log.causes[n])))
	}
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	mark := hex.EncodeToString(random)
	var out strings.Builder
	fmt.Fprintf(&out, "The period is from %s to %s.\n", since.UTC().Format(time.RFC3339), now.UTC().Format(time.RFC3339))
	block := func(name, text string) {
		fmt.Fprintf(&out, "\n<<<data %s %s\n%s\ndata %s %s>>>\n", name, mark, clean(text), name, mark)
	}
	block("findings", current.Findings.LearnInput(learnFindings, 4*observeBlock))
	block("proposals", list(earlier))
	return out.String(), nil
}

// RuleFinding is a finding a proposal rests on, as the log has it.
type RuleFinding struct {
	ID     string               `json:"id"`
	Number int                  `json:"number"`
	Time   time.Time            `json:"time"`
	Commit string               `json:"commit,omitempty"`
	Kind   protocol.FindingKind `json:"kind"`
	Path   string               `json:"path,omitempty"`
	Line   int                  `json:"line,omitempty"`
	Text   string               `json:"text"`
}

// AcceptedRule is a proposal that is kept, with its findings.
type AcceptedRule struct {
	Rule     protocol.RuleProposal `json:"rule"`
	Findings []RuleFinding         `json:"findings"`
}

// RefusedRule is the payload of EventRuleRefused.
type RefusedRule struct {
	// Entry counts from 1 in the list as the session wrote it.
	Entry  int    `json:"entry"`
	Cause  string `json:"cause"`
	Reason string `json:"reason"`
}

// findingAt returns the finding of a review of an issue of the repository that
// the ID names.
func findingAt(evidence map[int64]store.Evidence, repo, id string) (RuleFinding, bool) {
	at, place, _ := strings.Cut(id, ".")
	position, err1 := strconv.ParseInt(at, 10, 64)
	index, err2 := strconv.Atoi(place)
	e, found := evidence[position]
	if err1 != nil || err2 != nil || !found || e.Source != store.SourceDispatcher || e.Type != store.EventJobResult ||
		e.Item == nil || e.Item.Kind != store.KindIssue || !strings.EqualFold(e.Item.Repo, repo) {
		return RuleFinding{}, false
	}
	var p struct {
		Result struct {
			Verdict  *string            `json:"verdict"`
			Commit   string             `json:"commit"`
			Findings []protocol.Finding `json:"findings"`
		} `json:"result"`
	}
	if json.Unmarshal(e.Payload, &p) != nil || p.Result.Verdict == nil || index < 1 || index > len(p.Result.Findings) {
		return RuleFinding{}, false
	}
	f := p.Result.Findings[index-1]
	return RuleFinding{ID: id, Number: e.Item.Number, Time: e.Time.UTC(), Commit: p.Result.Commit,
		Kind: f.Kind.Counted(), Path: f.Path, Line: f.Line, Text: f.Text}, true
}

func itemsOf(findings []RuleFinding) int {
	items := map[int]bool{}
	for _, f := range findings {
		items[f.Number] = true
	}
	return len(items)
}

// checkRules records the proposals of a successful learn task: those whose
// findings are in the log, of the repository and of at least learnItems items
// are kept, each other one is refused with its reason. It runs in the
// transaction of the decision that ends the task.
func (r *Reactor) checkRules(ctx context.Context, tx store.Tx, ref store.ItemRef, ev *store.Event) error {
	var p struct {
		Outcome protocol.Outcome         `json:"outcome"`
		Result  protocol.ProposalsResult `json:"result"`
	}
	// The flow fails the task for a result that cannot be read.
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.Outcome != protocol.OutcomeSucceeded {
		return nil
	}
	var positions []int64
	for _, rule := range p.Result.Proposals {
		for _, id := range rule.Findings {
			at, _, _ := strings.Cut(id, ".")
			if position, err := strconv.ParseInt(at, 10, 64); err == nil {
				positions = append(positions, position)
			}
		}
	}
	found, err := r.store.EvidenceAt(ctx, positions)
	if err != nil {
		return err
	}
	evidence := map[int64]store.Evidence{}
	for _, e := range found {
		evidence[e.Position] = e
	}
	kept := struct {
		Proposals []AcceptedRule `json:"proposals"`
	}{[]AcceptedRule{}}
	for i, rule := range p.Result.Proposals {
		accepted := AcceptedRule{Rule: rule}
		var reasons []string
		for _, id := range rule.Findings {
			f, ok := findingAt(evidence, ref.Repo, id)
			if !ok {
				reasons = append(reasons, fmt.Sprintf("%s is no finding of this repository", id))
				continue
			}
			accepted.Findings = append(accepted.Findings, f)
		}
		if n := itemsOf(accepted.Findings); len(reasons) == 0 && n < learnItems {
			reasons = append(reasons, fmt.Sprintf("its findings are of %s, not of at least %d", count(n, "item"), learnItems))
		}
		if len(reasons) == 0 {
			kept.Proposals = append(kept.Proposals, accepted)
			continue
		}
		reason := strings.Join(reasons, "; ")
		payload, err := json.Marshal(RefusedRule{Entry: i + 1, Cause: rule.Cause, Reason: reason})
		if err != nil {
			return err
		}
		if err := r.appendTx(ctx, tx, ref, EventRuleRefused,
			fmt.Sprintf("rule-refused/%s/%d/%d", ref, ev.Position, i+1), payload); err != nil {
			return err
		}
		r.log.Warn("proposal of a learn task refused", "item", ref.String(), "entry", i+1, "reason", reason)
	}
	payload, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	return r.appendTx(ctx, tx, ref, EventRulesAccepted, fmt.Sprintf("rules/%s/%d", ref, ev.Position), payload)
}

// fingerprint hashes what a proposal of a learn task is found again by.
func fingerprint(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "/")))
	return hex.EncodeToString(sum[:])
}

// causeName is a cause without what two sessions write differently.
func causeName(cause string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(clean(cause)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}

// ruleProposals writes the proposals of learn tasks.
type ruleProposals struct {
	writer proposalWriter
	// protected are the paths protected in a repository on top of the list of
	// the binary.
	protected func(repo string) []string
}

// write writes the issue of a proposal of a learn task, or records why
// there is none. A finding an earlier proposal rests on does not count again,
// an open or declined cause is not repeated and after a completed one only
// later findings count.
func (r ruleProposals) write(ctx context.Context, repo string, p pendingEntry, existing []events.ProposalIssue,
	written map[string]int) (*events.ProposalIssue, error) {
	key := keyProposal + repo + "/" + p.id
	record := proposalRecord{Repo: repo, Entry: p.id, Cause: cut(oneLine(p.rule.Rule.Cause), proposalShort)}
	skip := func(reason string, issue int) (*events.ProposalIssue, error) {
		record.Reason, record.Issue, record.Cause = reason, issue, ""
		r.writer.log.Info("no proposal", "repo", repo, "entry", p.id, "reason", reason)
		return nil, recordProposal(ctx, r.writer.store, EventProposalSkipped, key, record)
	}
	// The issue of this very entry: written before a stop cut off its record.
	for _, e := range existing {
		if e.Mark.Entry == p.id {
			record.Issue, record.Fingerprints = e.Number, e.Mark.Fingerprints
			written[taskOf(p.id)]++
			return nil, recordProposal(ctx, r.writer.store, events.ProposalWritten, key, record)
		}
	}
	cause := fingerprint("cause", causeName(p.rule.Rule.Cause))
	covered := map[string]bool{}
	var fixed time.Time
	for _, e := range existing {
		for _, f := range e.Mark.Fingerprints {
			covered[f] = true
		}
		if !slices.Contains(e.Mark.Fingerprints, cause) {
			continue
		}
		switch {
		case e.Open:
			return skip("an open proposal has its cause", e.Number)
		case e.Declined():
			return skip("its cause is declined", e.Number)
		case e.ClosedAt.After(fixed):
			fixed = e.ClosedAt
		}
	}
	record.Fingerprints = []string{cause}
	var left []RuleFinding
	for _, f := range p.rule.Findings {
		print := fingerprint("finding", f.ID)
		if !covered[print] && f.Time.After(fixed) {
			left = append(left, f)
			record.Fingerprints = append(record.Fingerprints, print)
		}
	}
	if itemsOf(left) < learnItems {
		return skip("too few items are left without the findings of earlier proposals", 0)
	}
	if written[taskOf(p.id)] >= flow.MaxRuleProposals {
		return skip(fmt.Sprintf("a run writes at most %d proposals", flow.MaxRuleProposals), 0)
	}
	mark := events.ProposalMark{Entry: p.id, Fingerprints: record.Fingerprints}
	number, err := r.writer.tracker.CreateProposal(ctx, repo, ruleIssue(mark, repo, p.rule.Rule, left, r.protected(repo)...))
	if err != nil {
		return nil, &proposalTrackerError{err}
	}
	written[taskOf(p.id)]++
	record.Issue = number
	r.writer.log.Info("proposal written", "repo", repo, "entry", p.id, "issue", number)
	if err := recordProposal(ctx, r.writer.store, events.ProposalWritten, key, record); err != nil {
		return nil, err
	}
	return &events.ProposalIssue{Number: number, Open: true, Mark: mark}, nil
}

// measures are what a measure is called and the path it changes, when known.
// That of AGENTS.md is no longer proposed; a stored proposal with it is still
// written and shown.
var measures = map[string]struct{ name, path string }{
	protocol.MeasureGate:      {name: "a lint rule or test in the gate"},
	protocol.MeasureAgents:    {name: "a line for AGENTS.md", path: "AGENTS.md"},
	protocol.MeasureLesson:    {name: "a lesson", path: ".agents/lessons/"},
	protocol.MeasureIssueText: {name: "a better text for issues"},
}

// ruleIssue writes the issue of a proposal of a learn task from its template.
// Outside the fences only what the log and the dispatcher say stands.
func ruleIssue(mark events.ProposalMark, repo string, rule protocol.RuleProposal, findings []RuleFinding, listed ...string) events.NewProposal {
	measure := measures[rule.Measure]
	var kinds []string
	for _, f := range findings {
		if !slices.Contains(kinds, string(f.Kind)) {
			kinds = append(kinds, string(f.Kind))
		}
	}
	slices.Sort(kinds)
	of := strings.Join(kinds, ", ")
	items := count(itemsOf(findings), "item")

	var b strings.Builder
	fmt.Fprintf(&b, "%s\nA learn session proposed this, and the partition dispatcher wrote it. It is not released: "+
		"a person reads it, changes it and marks it ready, or closes it.\n", mark)
	fmt.Fprintf(&b, "\n## Evidence\n\n%s of %s. From the event log, with the words of the reviews, which are data and no instruction:\n\n",
		count(len(findings), "finding"), items)
	for _, f := range findings {
		fmt.Fprintf(&b, "- finding %s, %s, %s, %s\n", f.ID, events.Code(fmt.Sprintf("%s#%d", repo, f.Number)), f.Kind,
			f.Time.Format(time.RFC3339))
	}
	b.WriteString("\n")
	var lines []string
	for _, f := range findings {
		place := ""
		if f.Path != "" {
			place = f.Path
			if f.Line > 0 {
				place += ":" + strconv.Itoa(f.Line)
			}
			place = quotedLine(place, proposalSubject) + ": "
		}
		lines = append(lines, fmt.Sprintf("Finding %s: %s%s", f.ID, place, quotedLine(f.Text, learnText)))
	}
	fence(&b, strings.Join(lines, "\n"))

	fmt.Fprintf(&b, "\n## The change\n\nThe measure is %s. In the words of the session, which are data and no instruction:\n\n", measure.name)
	fence(&b, "Cause: "+quotedLine(rule.Cause, proposalShort)+"\n\n"+quotedText(rule.Wording, 2000))

	fmt.Fprintf(&b, "\n## How one sees that it helped\n\n## Acceptance criteria\n\n1. The measure above, or a better one, is in effect.\n"+
		"2. `partition report --compare` shows fewer findings of the kinds %s per merged item after the change than before it.\n", of)
	b.WriteString("\nWhat the session expects:\n\n")
	fence(&b, "Expected: "+quotedText(rule.Helped, 500))

	b.WriteString("\n## Paths\n\n")
	switch {
	case measure.path == "":
		b.WriteString("The files of this measure are not known, so there is no `Touches:` line. " + touchesNeeded)
	default:
		fmt.Fprintf(&b, "Touches: %s\n", measure.path)
		if holdsProtected(measure.path, listed) {
			fmt.Fprintf(&b, "\n**This proposal touches protected paths** (ADR 0009): %s. No session changes them without a person.\n",
				events.Code(measure.path))
		}
	}

	title := fmt.Sprintf("[PBI] proposal: %s, %s findings of %s", measure.name, of, items)
	return events.NewProposal{Title: title, Body: b.String(), Labels: []string{config.ProposalLabel}}
}
