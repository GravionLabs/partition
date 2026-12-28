package worker

// The version the dispatcher asks for (docs/worker.md, "Follow the version of
// the dispatcher"). Every answer may name one. The worker takes one attempt at
// a time beside its other work and says with its registration why it is not the
// version it was asked for. How a version is installed and exchanged for is
// not known here.

import (
	"context"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// Follow is how a worker goes on as a version the dispatcher asks for.
type Follow struct {
	// Allowed says whether the worker follows; it reports that.
	Allowed bool
	// Last, when set, returns the version tried last and why this worker is not
	// that version, or nothing. It waits for an attempt that is still open.
	Last func(ctx context.Context) (version, reason string)
	// Try installs a version and has the worker exchange itself. It returns
	// only when the worker goes on as it is, with the reason, or nil when there
	// was nothing to do. When ctx ends it undoes what it began.
	Try func(ctx context.Context, version string) error
}

// wanted holds the version the dispatcher asked for last and what came of it.
type wanted struct {
	mu sync.Mutex
	// version is empty when the dispatcher asks for none; answer is the number
	// of the exchange that said so, see Worker.asking.
	version string
	answer  uint64
	refused *protocol.RefusedVersion
	// told says that the dispatcher knows the refusal, dropped that it asked
	// for another version, or for none, since then: when it asks for the
	// refused one after that, the refusal does not hold it back.
	told, dropped bool
	signal        chan struct{}
}

func newWanted() *wanted { return &wanted{signal: make(chan struct{}, 1)} }

// ask takes the version of an answer, unless a later exchange was answered.
func (w *wanted) ask(answer uint64, version string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if answer < w.answer {
		return
	}
	w.answer, w.version = answer, version
	w.noteDropped()
	if version != "" {
		signalOn(w.signal)
	}
}

// tell notes that the dispatcher took a registration with this refusal. It is
// called after ask took the answer of that registration.
func (w *wanted) tell(refused *protocol.RefusedVersion) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if refused != nil && refused == w.refused {
		w.told = true
		w.noteDropped()
	}
}

func (w *wanted) noteDropped() {
	w.dropped = w.dropped || w.told && w.version != w.refused.Version
}

func (w *wanted) current() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.version
}

// take returns the version that is asked for and whether it is asked for anew
// since the dispatcher learned of the refusal. That refusal is dropped then: a
// registration during the new attempt would give it as the answer to that one.
func (w *wanted) take() (version string, anew bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	version, anew = w.version, w.dropped
	if version != "" && anew {
		w.refused, w.told, w.dropped = nil, false, false
	}
	return version, anew
}

func (w *wanted) refusal() *protocol.RefusedVersion {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.refused
}

// refuse stores what the registration says and reports whether that is new.
func (w *wanted) refuse(next *protocol.RefusedVersion) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	same := w.refused == next || w.refused != nil && next != nil && *w.refused == *next
	w.refused, w.told, w.dropped = next, false, false
	return !same
}

// begun runs what waits for the registration and then follows the version the
// dispatcher asks for, until the returned function is called. A helper leaves
// that to its worker.
func (w *Worker) begun(ctx context.Context) (stop func(), err error) {
	if w.registered != nil {
		if err := w.registered(); err != nil {
			return nil, err
		}
	}
	if w.helps != nil || w.versions.Try == nil {
		return func() {}, nil
	}
	ctx, cancel := context.WithCancel(ctx)
	var following sync.WaitGroup
	following.Go(func() { w.followVersions(ctx) })
	return func() {
		cancel()
		following.Wait()
	}, nil
}

func (w *Worker) followVersions(ctx context.Context) {
	if w.versions.Last != nil {
		if version, reason := w.versions.Last(ctx); version != "" {
			w.tellRefused(protocol.NewRefusedVersion(version, reason))
		}
	}
	// A version that was refused is looked at again only after a while, or when
	// a person has it asked for again: most reasons stay, and one such as a
	// missing network goes.
	var refused string
	var again time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wanted.signal:
		}
		version, anew := w.wanted.take()
		if version == "" || version == refused && !anew && time.Now().Before(again) {
			continue
		}
		err := w.versions.Try(ctx, version)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			refused = ""
			w.tellRefused(nil)
			if anew { // take dropped a refusal the dispatcher may still have
				signalOn(w.settings.changed)
			}
			continue
		}
		refused, again = version, time.Now().Add(w.timing.follow)
		w.log.Warn("the version the dispatcher asks for is not taken", "version", w.version, "wanted", version, "error", err)
		w.tellRefused(protocol.NewRefusedVersion(version, err.Error()))
	}
}

// tellRefused has the registration say what came of an attempt, also the same
// again: the dispatcher forgets it when it asks anew.
func (w *Worker) tellRefused(refused *protocol.RefusedVersion) {
	if w.wanted.refuse(refused) || refused != nil {
		signalOn(w.settings.changed)
	}
}
