// The activity of a period is its merges with their time and the times of
// trouble as spans (docs/read.md, "Activity of a period").

package report

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// Merge is one merge of a period, by partition or by hand.
type Merge struct {
	Time   time.Time
	Repo   string
	Number int
	Title  string
}

// Span is a time of trouble; Kind is one of the protocol.Span constants.
type Span struct {
	Kind, Repo, Title string
	Number            int
	From              time.Time
	// To is nil while the span lasts.
	To *time.Time
}

// Activity is what happened in a period, the oldest first.
type Activity struct {
	Merges []Merge
	Spans  []Span
}

// Activity are the merges of the items the reader may see, those Totals
// counts, and the spans built from evs, which store.ReadActivity read for the
// same reader, repository and start.
func (p *Period) Activity(evs []store.Event) (Activity, error) {
	records := ofItems(p.records, p.visible)
	r, err := build(records, p.since, p.end, p.repo)
	if err != nil {
		return Activity{}, err
	}
	titles, err := titlesOf(records.Events)
	if err != nil {
		return Activity{}, err
	}
	out := Activity{Merges: []Merge{}}
	for _, item := range r.Items {
		if at := item.MergedWithin(); at != nil {
			ref := store.ItemRef{Repo: item.Repo, Number: item.Number}
			out.Merges = append(out.Merges, Merge{Time: *at, Repo: item.Repo, Number: item.Number, Title: titles[ref]})
		}
	}
	slices.SortFunc(out.Merges, func(a, b Merge) int {
		return cmp.Or(a.Time.Compare(b.Time), strings.Compare(a.Repo, b.Repo), cmp.Compare(a.Number, b.Number))
	})
	// A period that has not begun has no span either.
	if p.since.After(p.ReadAt) {
		out.Spans = []Span{}
		return out, nil
	}
	spans, err := buildSpans(evs, span{p.since, p.end})
	if err != nil {
		return Activity{}, err
	}
	// What still lasts of a repository that was removed waits for nobody, as in
	// the state.
	out.Spans = slices.DeleteFunc(spans, func(s Span) bool {
		return s.To == nil && s.Number > 0 && !p.accepted(s.Repo)
	})
	return out, nil
}

// accepted says whether the repository is still one of the instance; without a
// map of repositories every one is.
func (p *Period) accepted(repo string) bool {
	if len(p.repoUsers) == 0 {
		return true
	}
	for name := range p.repoUsers {
		if strings.EqualFold(name, repo) {
			return true
		}
	}
	return false
}

// titlesOf are the titles of the last acceptance of each item.
func titlesOf(evs []store.Event) (map[store.ItemRef]string, error) {
	titles := map[store.ItemRef]string{}
	for _, ev := range evs {
		if ev.Type != events.ItemAccepted || ev.Item == nil {
			continue
		}
		var p events.Item
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return nil, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
		titles[store.ItemRef{Repo: ev.Item.Repo, Number: ev.Item.Number}] = p.Title
	}
	return titles, nil
}

// waiting is what an item or a release waits for a person with.
type waiting struct {
	title string
	// inStep says that the step waits for a person, withdrawn that the issue is
	// closed or its acceptance taken back, so that nobody is waited for.
	inStep, withdrawn bool
	// open is the span that lasts, nil for none.
	open *Span
}

// spanBuilder follows the events in order; done are the spans that ended.
type spanBuilder struct {
	done  []Span
	bases map[string]*Span
	items map[store.ItemRef]*waiting
	idle  *Span
}

// buildSpans builds from events in the order of the log the spans that reach
// into the period: those that began before its end and lasted past its start.
func buildSpans(evs []store.Event, period span) ([]Span, error) {
	b := spanBuilder{bases: map[string]*Span{}, items: map[store.ItemRef]*waiting{}}
	for _, ev := range evs {
		var err error
		switch ev.Type {
		case events.BaseRed, events.BaseGreen:
			err = b.base(ev)
		case store.EventIdleStarted, store.EventIdleEnded:
			err = b.idleTime(ev)
		case flow.EventStepChanged, events.ItemAccepted, events.ItemWithdrawn, events.ItemClosed:
			err = b.item(ev)
		}
		if err != nil {
			return nil, fmt.Errorf("event %d (%s): %w", ev.Position, ev.Type, err)
		}
	}
	for _, s := range b.bases {
		b.done = append(b.done, *s)
	}
	for _, w := range b.items {
		if w.open != nil {
			b.done = append(b.done, *w.open)
		}
	}
	if b.idle != nil {
		b.done = append(b.done, *b.idle)
	}
	out := slices.DeleteFunc(b.done, func(s Span) bool {
		return !s.From.Before(period.to) || s.To != nil && !s.To.After(period.from)
	})
	if out == nil {
		out = []Span{}
	}
	slices.SortFunc(out, func(a, b Span) int {
		return cmp.Or(a.From.Compare(b.From), strings.Compare(a.Kind, b.Kind), strings.Compare(a.Repo, b.Repo),
			cmp.Compare(a.Number, b.Number))
	})
	return out, nil
}

func (b *spanBuilder) end(s *Span, at time.Time) {
	s.To = &at
	b.done = append(b.done, *s)
}

// base follows a base: the first red of a phase begins it, a green ends it.
func (b *spanBuilder) base(ev store.Event) error {
	var p struct {
		Repo string `json:"repo"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return err
	}
	open := b.bases[p.Repo]
	switch {
	case ev.Type == events.BaseRed && open == nil:
		b.bases[p.Repo] = &Span{Kind: protocol.SpanBaseRed, Repo: p.Repo, From: ev.Time.UTC()}
	case ev.Type == events.BaseGreen && open != nil:
		b.end(open, ev.Time.UTC())
		delete(b.bases, p.Repo)
	}
	return nil
}

// idleTime follows the idle times, which begin with their quiet time and not
// with the event that records them.
func (b *spanBuilder) idleTime(ev store.Event) error {
	if ev.Type == store.EventIdleEnded {
		if b.idle != nil {
			b.end(b.idle, ev.Time.UTC())
			b.idle = nil
		}
		return nil
	}
	var p store.Idle
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return err
	}
	if b.idle == nil {
		b.idle = &Span{Kind: protocol.SpanIdle, From: p.Since.UTC()}
	}
	return nil
}

// item follows an item, which waits in the step handover, or a release, which
// waits in the steps flow.ReleaseNeedsPerson names.
func (b *spanBuilder) item(ev store.Event) error {
	if ev.Item == nil || ev.Item.Kind != store.KindIssue && ev.Item.Kind != store.KindRelease {
		return nil
	}
	w := b.items[*ev.Item]
	if w == nil {
		w = &waiting{}
		b.items[*ev.Item] = w
	}
	switch ev.Type {
	case events.ItemAccepted:
		var p events.Item
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return err
		}
		w.title, w.withdrawn = p.Title, false
	case events.ItemWithdrawn, events.ItemClosed:
		w.withdrawn = true
	case flow.EventStepChanged:
		var p struct {
			To string `json:"to"`
		}
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return err
		}
		if ev.Item.Kind == store.KindRelease {
			w.inStep = flow.ReleaseNeedsPerson(p.To)
		} else {
			w.inStep = p.To == flow.StepHandover
		}
	}
	waits := w.inStep && !w.withdrawn
	switch {
	case waits && w.open == nil:
		w.open = &Span{Kind: protocol.SpanHandover, Repo: ev.Item.Repo, Number: ev.Item.Number, From: ev.Time.UTC()}
		if ev.Item.Kind == store.KindRelease {
			w.open.Kind = protocol.SpanReleaseWaiting
		}
	case !waits && w.open != nil:
		b.end(w.open, ev.Time.UTC())
		w.open = nil
	}
	if w.open != nil {
		w.open.Title = w.title
	}
	return nil
}
