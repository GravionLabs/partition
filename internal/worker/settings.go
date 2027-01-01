package worker

// The settings of the operation (ADR 0010, docs/worker.md): the dispatcher sends
// them from the store. The worker checks each value itself, keeps the one before
// for a refused one and registers again after a change. For one release a value
// that worker.yaml still sets holds as long as the store has none.

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
)

// The keys of the settings; tiers holds the model and effort of a tier.
const (
	keySlots     = "slots"
	keyShares    = "shares"
	keyLend      = "lend"
	keyTimeLimit = "time_limit"
	keyGrace     = "grace"
	keyKept      = "remove_kept_after"
	keyTiers     = "tiers"
	keyLean      = protocol.SettingLeanSessions
)

// inForce is what holds at one moment. It is never changed: a session keeps
// the one it started with.
type inForce struct {
	revision int64
	slots    int
	shares   []Share
	lend     bool
	// lean starts sessions with a smaller start context.
	lean             bool
	timeLimit, grace time.Duration
	// removeKept is the age after which a safe kept worktree is removed; 0
	// is never.
	removeKept time.Duration
	// tiers are the values of the dispatcher it took, by harness and tier.
	tiers map[string]map[string]protocol.TierValues
	// sent names the keys whose value is the dispatcher's.
	sent    map[string]bool
	refused []protocol.RefusedSetting
}

// defaultRemoveKept is remove_kept_after without a value of the store.
const defaultRemoveKept = 7 * 24 * time.Hour

// fromFile is what holds without a value of the store: that of the file, else
// the built-in one.
func (c Config) fromFile() inForce {
	return inForce{
		slots: c.Slots, shares: c.Shares, lend: c.Lend == nil || *c.Lend,
		timeLimit: time.Duration(c.TimeLimit), grace: time.Duration(c.Grace),
		removeKept: defaultRemoveKept, sent: map[string]bool{},
	}
}

// settings holds what the dispatcher sent last and what came of it.
type settings struct {
	mu sync.Mutex
	// current is nil until the dispatcher sent settings.
	current *inForce
	// asked numbers the exchanges, applied is that of the last answer taken:
	// an answer to an earlier question does not undo a later one.
	asked, applied uint64
	// last is the settings as they were sent last.
	last []byte
	// wake tells the loop of Run of a change; changed tells the registration,
	// also of new figures of the kept worktrees.
	wake, changed chan struct{}
}

func newSettings() *settings {
	return &settings{wake: make(chan struct{}, 1), changed: make(chan struct{}, 1)}
}

func signalOn(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// inForce returns what holds now.
func (w *Worker) inForce() inForce {
	w.settings.mu.Lock()
	defer w.settings.mu.Unlock()
	return w.held()
}

func (w *Worker) held() inForce {
	if w.settings.current != nil {
		return *w.settings.current
	}
	return w.config.fromFile()
}

// asking numbers an exchange before it is sent; the returned function takes
// the settings and the wanted version of its answer.
func (w *Worker) asking() func(*protocol.SentSettings, string) {
	s := w.settings
	s.mu.Lock()
	s.asked++
	number := s.asked
	s.mu.Unlock()
	return func(sent *protocol.SentSettings, version string) {
		w.apply(number, sent)
		w.wanted.ask(number, version)
	}
}

// apply puts the settings of an answer in force. An answer without settings
// says nothing.
func (w *Worker) apply(number uint64, sent *protocol.SentSettings) {
	if sent == nil {
		return
	}
	data, err := json.Marshal(sent)
	if err != nil {
		w.log.Warn("settings of the dispatcher not read", "error", err)
		return
	}
	s := w.settings
	s.mu.Lock()
	defer s.mu.Unlock()
	if number < s.applied {
		return
	}
	s.applied = number
	if string(data) == string(s.last) {
		return
	}
	s.last = data
	before := w.held()
	next := w.decide(*sent, before)
	s.current = &next

	if next.revision != before.revision {
		w.log.Info("settings of the dispatcher applied", "revision", next.revision, "slots", next.slots)
	}
	for _, r := range next.refused {
		w.log.Warn("setting of the dispatcher refused, the value before stays", "key", r.Key, "reason", r.Reason)
	}
	if ignored := w.ignoredKeys(next); len(ignored) > 0 && !slices.Equal(ignored, w.ignoredKeys(before)) {
		w.log.Warn("keys of worker.yaml are ignored, the store has a value for them; change it with partition settings worker or in the web app and delete them here",
			"keys", strings.Join(ignored, ", "))
	}
	signalOn(s.wake)
	if next.revision != before.revision || next.slots != before.slots || !slices.Equal(next.refused, before.refused) {
		signalOn(s.changed)
	}
}

// ignoredKeys are the keys worker.yaml sets whose value is the store's.
func (w *Worker) ignoredKeys(in inForce) []string {
	keys := slices.DeleteFunc(slices.Sorted(maps.Keys(in.sent)), func(key string) bool { return !w.config.keys[key] })
	for _, h := range w.config.Harnesses {
		for _, name := range slices.Sorted(maps.Keys(h.Tiers)) {
			tier, v := h.Tiers[name], in.tiers[h.Harness][name]
			at := "harnesses[" + h.Harness + "].tiers." + name
			if tier.Model != "" && v.Model != "" {
				keys = append(keys, at+".model")
			}
			if tier.Effort != "" && v.Effort != "" {
				keys = append(keys, at+".effort")
			}
		}
	}
	return keys
}

// decide checks each sent value. A key that is not sent has the value of
// fromFile, a refused one the value before.
func (w *Worker) decide(sent protocol.SentSettings, before inForce) inForce {
	next := w.config.fromFile()
	next.revision = sent.Revision
	refuse := func(key, reason string) {
		next.refused = append(next.refused, protocol.RefusedSetting{Key: key, Reason: reason})
		if before.sent[key] {
			next.sent[key] = true
		}
	}

	if v := sent.Slots; v != nil {
		if *v < 1 {
			refuse(keySlots, "slots must be at least 1")
			next.slots = before.slots
		} else {
			next.slots, next.sent[keySlots] = *v, true
		}
	}
	if v := sent.Shares; v != nil {
		if err := config.CheckShares(*v, &next.slots); err != nil {
			refuse(keyShares, "not valid shares, or their sum is above the slots")
			next.shares = before.shares
		} else {
			next.shares, next.sent[keyShares] = *v, true
		}
	}
	if v := sent.Lend; v != nil {
		next.lend, next.sent[keyLend] = *v, true
	}
	for _, d := range []struct {
		key    string
		value  *string
		target *time.Duration
		before time.Duration
	}{
		{keyTimeLimit, sent.TimeLimit, &next.timeLimit, before.timeLimit},
		{keyGrace, sent.Grace, &next.grace, before.grace},
	} {
		if d.value == nil {
			continue
		}
		if parsed, err := time.ParseDuration(*d.value); err != nil || parsed <= 0 {
			refuse(d.key, "not a positive duration")
			*d.target = d.before
		} else {
			*d.target, next.sent[d.key] = parsed, true
		}
	}

	switch v := sent.RemoveKeptAfter; {
	case v == nil:
	case *v == protocol.KeptOff:
		next.removeKept, next.sent[keyKept] = 0, true
	default:
		if parsed, err := time.ParseDuration(*v); err != nil || parsed <= 0 {
			refuse(keyKept, "not a positive duration or off")
			next.removeKept = before.removeKept
		} else {
			next.removeKept, next.sent[keyKept] = parsed, true
		}
	}

	if v := sent.LeanSessions; v != nil {
		if reason := w.leanReason(); *v && reason != "" {
			refuse(keyLean, reason)
			next.lean = before.lean
		} else {
			next.lean, next.sent[keyLean] = *v, true
		}
	}

	w.decideTiers(sent.Tiers, before, &next)
	return next
}

// leanReason says why a harness of the worker cannot start lean sessions; empty
// when every one can.
func (w *Worker) leanReason() string {
	for _, h := range w.config.Harnesses {
		if reason := w.agents[h.Harness].leanRefusal(h); reason != "" {
			return reason
		}
	}
	return ""
}

// announce registers the worker again after each change of its settings or of
// its kept worktrees, until the dispatcher takes it.
func (w *Worker) announce(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.settings.changed:
		}
		for {
			err := w.registerAgain(ctx)
			if err == nil || ctx.Err() != nil {
				break
			}
			w.log.Warn("registration after a change failed, tried again", "error", err)
			select {
			case <-ctx.Done():
				return
			case <-w.settings.changed:
			case <-time.After(w.timing.pull):
			}
		}
	}
}
