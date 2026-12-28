// The evidence of a proposal: what the log says about the events an entry names,
// from which its fingerprint, its criteria and its files follow.

package dispatcher

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// grounds is what the log says about the events of an entry.
type grounds struct {
	all []store.Evidence
	// class is that of the tokens, the strongest among the events.
	class  int
	tokens []string
	// redKeys are the keys of the base.red events among them and of those their
	// handovers for a red base happened in; phase names the last and
	// phaseStart is when it began.
	redKeys    []string
	phase      string
	phaseStart time.Time
}

// redPhase is the base.red event that began a red phase.
type redPhase struct {
	position int64
	key      string
	start    time.Time
}

// redHandovers are the handovers for a red base among the evidence.
func redHandovers(all []store.Evidence) ([]store.Evidence, error) {
	var out []store.Evidence
	for _, e := range all {
		if e.Source != store.SourceDispatcher || e.Type != events.TrackerWrite || e.Item == nil {
			continue
		}
		var w write
		if err := json.Unmarshal(e.Payload, &w); err != nil {
			return nil, fmt.Errorf("event %d: %w", e.Position, err)
		}
		if w.Action.Kind == flow.ActionHandover && flow.ForRedBase(w.Action.Reason) {
			out = append(out, e)
		}
	}
	return out, nil
}

// baseChanges are the events in which the base of a repository turned red or
// green, in the order of the log.
type baseChanges []store.Event

// phaseAt is the last change before a position; red says whether it began a red
// phase.
func (b baseChanges) phaseAt(position int64) (phase redPhase, red bool) {
	for _, e := range slices.Backward(b) {
		if e.Position < position {
			return redPhase{position: e.Position, key: e.Key, start: e.Time}, e.Type == events.BaseRed
		}
	}
	return redPhase{}, false
}

// repairPhase is the red phase of the last repair session before a position of
// the history of an item.
func (b baseChanges) repairPhase(history []store.Event, position int64) (phase redPhase, red bool) {
	for _, e := range slices.Backward(history) {
		if e.Type == flow.EventRepairSession && e.Position < position {
			return b.phaseAt(e.Position)
		}
	}
	return redPhase{}, false
}

func readBaseChanges(ctx context.Context, s repoEventStore, repo string) (baseChanges, error) {
	var out baseChanges
	for _, typ := range []string{events.BaseRed, events.BaseGreen} {
		found, err := s.RepoEventsSince(ctx, events.SourceGitHub, typ, time.Time{})
		if err != nil {
			return nil, err
		}
		for _, e := range found {
			var p events.GreenBase
			if err := json.Unmarshal(e.Payload, &p); err != nil {
				return nil, fmt.Errorf("event %d: %w", e.Position, err)
			}
			if strings.EqualFold(p.Repo, repo) {
				out = append(out, e)
			}
		}
	}
	slices.SortFunc(out, func(a, b store.Event) int { return int(a.Position - b.Position) })
	return out, nil
}

// readHandoverPhases returns the red phases of the handovers for a red base
// among the evidence: a session is given the position of a handover, never that
// of a base.red. The phase is the one the base was in at the handover, or, when
// it had turned green by then, at the repair session that looked at it.
func readHandoverPhases(ctx context.Context, s entryStore, repo string, all []store.Evidence) ([]redPhase, error) {
	handovers, err := redHandovers(all)
	if err != nil || len(handovers) == 0 {
		return nil, err
	}
	base, err := readBaseChanges(ctx, s, repo)
	if err != nil {
		return nil, err
	}
	var out []redPhase
	for _, h := range handovers {
		phase, red := base.phaseAt(h.Position)
		if !red {
			history, err := s.EventsAfter(ctx, *h.Item, 0)
			if err != nil {
				return nil, err
			}
			phase, red = base.repairPhase(history, h.Position)
		}
		if red {
			out = append(out, phase)
		}
	}
	return out, nil
}

// Classes of evidence, the strongest first.
const (
	classRedBase = iota
	classCheck
	classHandover
	classSession
	classOther
)

// readEvidence finds the kind and subject of the evidence, from which the
// fingerprint and everything of the issue but its free text follow. Weaker
// events beside stronger ones change nothing.
func readEvidence(all []store.Evidence, phases []redPhase) (grounds, error) {
	out := grounds{all: all, class: classOther}
	red := slices.Clone(phases)
	add := func(class int, subject ...string) {
		for i := range subject {
			subject[i] = cut(oneLine(subject[i]), proposalSubject)
		}
		token := strings.Join(subject, "/")
		switch {
		case class > out.class:
			return
		case class < out.class:
			out.class, out.tokens = class, nil
		}
		if !slices.Contains(out.tokens, token) {
			out.tokens = append(out.tokens, token)
		}
	}
	for _, e := range all {
		var p struct {
			Failed  []events.FailedCheck `json:"failed_checks"`
			Check   string               `json:"check"`
			Outcome string               `json:"outcome"`
			Action  flow.Action          `json:"action"`
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return out, fmt.Errorf("event %d: %w", e.Position, err)
		}
		role := e.Role
		if role == "" {
			role = "none"
		}
		switch {
		case e.Source == events.SourceGitHub && e.Type == events.BaseRed && len(p.Failed) > 0:
			red = append(red, redPhase{position: e.Position, key: e.Key, start: e.Time})
			for _, c := range p.Failed {
				// Both are a check: a red base and a failed check of one
				// name have one fingerprint.
				add(classRedBase, "check", c.Name)
			}
		case e.Source == events.SourceGitHub && e.Type == events.ChecksCompleted && len(p.Failed) > 0:
			for _, c := range p.Failed {
				add(classCheck, "check", c.Name)
			}
		case e.Source == events.SourceGitHub && e.Type == events.CheckFlaky && p.Check != "":
			add(classCheck, "flaky check", p.Check)
		case e.Source == store.SourceDispatcher && e.Type == events.TrackerWrite && p.Action.Kind == flow.ActionHandover:
			add(classHandover, "handover", role, handoverKind(p.Action.Reason))
		case e.Source == store.SourceDispatcher && e.Type == store.EventJobResult && p.Outcome == string(protocol.OutcomeFailed):
			add(classSession, "failed session", role)
		case e.Source == store.SourceDispatcher && e.Type == store.EventJobLeaseLost:
			add(classSession, "lost lease", role)
		default:
			add(classOther, "event", e.Type, role)
		}
	}
	slices.Sort(out.tokens)
	out.tokens = out.tokens[:min(len(out.tokens), maxEvidenceTokens)]
	slices.SortFunc(red, func(a, b redPhase) int { return int(a.position - b.position) })
	for _, p := range slices.CompactFunc(red, func(a, b redPhase) bool { return a.position == b.position }) {
		out.redKeys = append(out.redKeys, p.key)
		out.phaseStart = p.start
	}
	if len(out.redKeys) > 0 {
		sum := sha256.Sum256([]byte(out.redKeys[len(out.redKeys)-1]))
		out.phase = hex.EncodeToString(sum[:])
	}
	return out, nil
}

var (
	commitHashes = regexp.MustCompile(`\b[0-9a-f]{7,64}\b`)
	numbers      = regexp.MustCompile(`#?\d+`)
)

// handoverKind is the reason of a handover without what differs from one case
// to the next: what follows a colon or semicolon, which a session may have
// written, commit hashes and numbers.
func handoverKind(reason string) string {
	if i := strings.IndexAny(reason, ":;"); i >= 0 {
		reason = reason[:i]
	}
	// Hashes first: replacing their digits would leave their letters.
	reason = commitHashes.ReplaceAllString(reason, "SHA")
	return strings.Join(strings.Fields(numbers.ReplaceAllString(reason, "N")), " ")
}

func (e grounds) fingerprints() []string {
	out := make([]string, len(e.tokens))
	for i, t := range e.tokens {
		sum := sha256.Sum256([]byte(t))
		out[i] = hex.EncodeToString(sum[:])
	}
	return out
}

// defect is a bug issue that names an item as its cause.
type defect struct{ issue, item int }

// readDefects returns the defects of a repository that were not withdrawn since
// they were last reported, by their issue and item.
func readDefects(ctx context.Context, s repoEventStore, repo string) ([]defect, error) {
	last := map[defect]store.Event{}
	for _, typ := range []string{events.DefectReported, events.DefectWithdrawn} {
		all, err := s.RepoEventsSince(ctx, events.SourceGitHub, typ, time.Time{})
		if err != nil {
			return nil, err
		}
		for _, e := range all {
			var d events.Defect
			if err := json.Unmarshal(e.Payload, &d); err != nil {
				return nil, fmt.Errorf("event %d: %w", e.Position, err)
			}
			if of := (defect{d.Issue, d.Item}); strings.EqualFold(d.Repo, repo) && e.Position > last[of].Position {
				last[of] = e
			}
		}
	}
	var out []defect
	for of, e := range last {
		if e.Type == events.DefectReported {
			out = append(out, of)
		}
	}
	slices.SortFunc(out, func(a, b defect) int { return cmp.Or(cmp.Compare(a.issue, b.issue), cmp.Compare(a.item, b.item)) })
	return out, nil
}

// versionStart is a start of the dispatcher.
type versionStart struct {
	position int64
	at       time.Time
	version  string
}

func readVersionStarts(ctx context.Context, s repoEventStore) ([]versionStart, error) {
	starts, err := s.RepoEventsSince(ctx, store.SourceDispatcher, store.EventDispatcherStarted, time.Time{})
	if err != nil {
		return nil, err
	}
	var out []versionStart
	for _, e := range starts {
		var p struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d: %w", e.Position, err)
		}
		out = append(out, versionStart{e.Position, e.Time, p.Version})
	}
	return out, nil
}

// installedAfter is the first start of a new version of the dispatcher after
// at, nil without one.
func installedAfter(starts []versionStart, at time.Time) *versionStart {
	version := ""
	for _, s := range starts {
		if s.at.After(at) && s.version != version {
			return &s
		}
		version = s.version
	}
	return nil
}

// acceptedPaths are the files the issues of items named at their last
// acceptance, from the history of each: the only files the log knows about
// them.
func acceptedPaths(histories ...[]store.Event) ([]string, error) {
	var out []string
	for _, history := range histories {
		for _, a := range slices.Backward(history) {
			if a.Type != events.ItemAccepted {
				continue
			}
			var item events.Item
			if err := json.Unmarshal(a.Payload, &item); err != nil {
				return nil, fmt.Errorf("event %d: %w", a.Position, err)
			}
			for _, p := range item.Paths {
				if pathForm.MatchString(p) && len(p) <= proposalSubject && !slices.Contains(out, p) {
					out = append(out, p)
				}
			}
			break
		}
	}
	slices.Sort(out)
	return out[:min(len(out), maxProposalPaths)], nil
}
