package worker

// The settings the dispatcher sends (ADR 0010, docs/worker.md): the worker
// checks each value itself, keeps the one before for a refused one and
// registers again after a change.

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
)

// The keys the dispatcher may send a value for: those of worker.yaml, and
// tiers, which holds model and effort of harnesses[].tiers.
const (
	keySlots        = "slots"
	keyShares       = "shares"
	keyLend         = "lend"
	keyTimeLimit    = "time_limit"
	keyGrace        = "grace"
	keyRepositories = "repositories"
	keyWorktreeDir  = "worktree_dir"
	keyTiers        = "tiers"
)

// places are where the clones and the worktrees are.
type places struct {
	Repositories string `json:"repositories"`
	WorktreeDir  string `json:"worktree_dir"`
	// root bounds clones and worktrees when one of the paths is of the
	// dispatcher; else it is empty.
	root string
}

func (p places) same(q places) bool {
	return p.Repositories == q.Repositories && p.WorktreeDir == q.WorktreeDir
}

func (p places) clone(owner, repo string) string {
	return strings.NewReplacer("{owner}", owner, "{repo}", repo).Replace(p.Repositories)
}

// inForce is what holds at one moment. It is never changed: a session keeps
// the one it started with.
type inForce struct {
	revision         int64
	slots            int
	shares           []Share
	lend             bool
	timeLimit, grace time.Duration
	places           places
	// tiers are the values of the dispatcher it took, by harness and tier.
	tiers map[string]map[string]protocol.TierValues
	// sent names the keys whose value is the dispatcher's.
	sent    map[string]bool
	refused []protocol.RefusedSetting
}

// fromFile is what holds without a value of the dispatcher.
func (c Config) fromFile() inForce {
	return inForce{
		slots: c.Slots, shares: c.Shares, lend: c.Lend == nil || *c.Lend,
		timeLimit: time.Duration(c.TimeLimit), grace: time.Duration(c.Grace),
		places: places{Repositories: c.Repositories, WorktreeDir: c.WorktreeDir},
		sent:   map[string]bool{},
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
// the settings of its answer.
func (w *Worker) asking() func(*protocol.SentSettings) {
	s := w.settings
	s.mu.Lock()
	s.asked++
	number := s.asked
	s.mu.Unlock()
	return func(sent *protocol.SentSettings) { w.apply(number, sent) }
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
	// Recorded before a session can use the new paths.
	if !next.places.same(before.places) {
		w.remember(next.places)
		w.recountKept()
	}
	s.current = &next

	if next.revision != before.revision {
		w.log.Info("settings of the dispatcher applied", "revision", next.revision, "slots", next.slots)
	}
	for _, r := range next.refused {
		w.log.Warn("setting of the dispatcher refused, the value before stays", "key", r.Key, "reason", r.Reason)
	}
	if ignored := w.ignoredKeys(next); len(ignored) > 0 && !slices.Equal(ignored, w.ignoredKeys(before)) {
		w.log.Info("keys of worker.yaml do not count, the dispatcher sends a value", "keys", strings.Join(ignored, ", "))
	}
	signalOn(s.wake)
	if next.revision != before.revision || next.slots != before.slots || !slices.Equal(next.refused, before.refused) {
		signalOn(s.changed)
	}
}

// ignoredKeys are the keys worker.yaml sets whose value is the dispatcher's.
func (w *Worker) ignoredKeys(in inForce) []string {
	keys := slices.DeleteFunc(slices.Sorted(maps.Keys(in.sent)), func(key string) bool { return !w.config.keys[key] })
	return slices.Clip(keys)
}

// decide checks each sent value. A key that is not sent has the value of the
// file, a refused one the value before.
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
		switch {
		case *v < 1:
			refuse(keySlots, "slots must be at least 1")
			next.slots = before.slots
		case w.config.MaxSlots != nil && *v > *w.config.MaxSlots:
			refuse(keySlots, "above max_slots of worker.yaml")
			next.slots = before.slots
		default:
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

	w.decideTiers(sent.Tiers, before, &next)

	root := w.config.Root
	if v := sent.Repositories; v != nil {
		pattern := filepath.Join(root, *v)
		reason := ""
		if config.CheckWorkerValues(protocol.WorkerValues{Repositories: v}, false) != nil {
			reason = "not a relative path with {owner} and {repo}"
		} else {
			reason = checkRepositories(root, pattern)
		}
		if reason == "" {
			next.places.Repositories, next.sent[keyRepositories] = pattern, true
		} else {
			refuse(keyRepositories, reason)
			next.places.Repositories = before.places.Repositories
		}
	}
	if v := sent.WorktreeDir; v != nil {
		reason := "not a relative path inside the clone"
		if config.CheckWorkerValues(protocol.WorkerValues{WorktreeDir: v}, false) == nil {
			reason = checkWorktreeDir(root, next.places.Repositories, *v)
		}
		if reason == "" {
			next.places.WorktreeDir, next.sent[keyWorktreeDir] = *v, true
		} else {
			refuse(keyWorktreeDir, reason)
			// The one before stays unless it does not fit the clones any more.
			if before.sent[keyWorktreeDir] && checkWorktreeDir(root, next.places.Repositories, before.places.WorktreeDir) == "" {
				next.places.WorktreeDir = before.places.WorktreeDir
			} else {
				delete(next.sent, keyWorktreeDir)
			}
		}
	}
	if next.sent[keyRepositories] || next.sent[keyWorktreeDir] {
		next.places.root = root
	}
	return next
}

// Why a path of the dispatcher is refused. They leave the machine, so they
// name no path.
const (
	noRoot      = "worker.yaml sets no root"
	badRoot     = "the root of worker.yaml cannot be resolved"
	unresolved  = "the path cannot be resolved"
	outsideRoot = "the path does not lie below root"
	notWritable = "the path cannot be written to"
)

// resolve returns path with its symbolic links resolved, as far as it exists,
// and the deepest part of it that exists.
func resolve(path string) (resolved, existing string, err error) {
	var rest []string
	path = filepath.Clean(path)
	for {
		_, err := os.Lstat(path)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) || filepath.Dir(path) == path {
			return "", "", err
		}
		rest = append([]string{filepath.Base(path)}, rest...)
		path = filepath.Dir(path)
	}
	// A link to nothing is an error here.
	existing, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", "", err
	}
	return filepath.Join(append([]string{existing}, rest...)...), existing, nil
}

// below reports whether path, resolved, lies below root, resolved.
func below(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".partition-check-*")
	if err != nil {
		return false
	}
	f.Close()
	return os.Remove(f.Name()) == nil
}

// fixedPrefix is the folder of pattern above its first placeholder.
func fixedPrefix(pattern string) string {
	for strings.Contains(pattern, "{") {
		pattern = filepath.Dir(pattern)
	}
	return pattern
}

// checkPrefix checks the folder the clones of pattern go into.
func checkPrefix(root, pattern string) (realRoot, reason string) {
	if root == "" {
		return "", noRoot
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", badRoot
	}
	resolved, existing, err := resolve(fixedPrefix(pattern))
	switch {
	case err != nil:
		return "", unresolved
	case resolved != realRoot && !below(realRoot, resolved):
		return "", outsideRoot
	case !writable(existing):
		return "", notWritable
	}
	return realRoot, ""
}

// existingClones are the clones pattern names that are on this machine.
func existingClones(pattern string) []string {
	found, _ := filepath.Glob(places{Repositories: pattern}.clone("*", "*"))
	return slices.DeleteFunc(found, func(clone string) bool {
		_, err := os.Stat(filepath.Join(clone, ".git"))
		return err != nil
	})
}

// ownerName is what an owner can be called. Other folders, as lost+found or
// hidden ones, are not folders of an owner.
var ownerName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// existingFolders are the folders above the clones of pattern that have a
// placeholder and are on this machine, links included, the upper ones first.
func existingFolders(pattern string) []string {
	var found []string
	for dir := filepath.Dir(pattern); strings.Contains(dir, "{"); dir = filepath.Dir(dir) {
		matches, _ := filepath.Glob(places{Repositories: dir}.clone("*", "*"))
		matches = slices.DeleteFunc(matches, func(match string) bool {
			if filepath.Base(dir) == "{owner}" && !ownerName.MatchString(filepath.Base(match)) {
				return true
			}
			// A link to nothing stays.
			info, err := os.Stat(match)
			return err == nil && !info.IsDir()
		})
		found = append(matches, found...)
	}
	return found
}

// checkRepositories says why pattern is not taken; empty takes it.
func checkRepositories(root, pattern string) string {
	realRoot, reason := checkPrefix(root, pattern)
	if reason != "" {
		return reason
	}
	for _, path := range append(existingFolders(pattern), existingClones(pattern)...) {
		if reason := checkFolder(realRoot, path); reason != "" {
			return reason
		}
	}
	return ""
}

// checkFolder says why path, a clone or a folder of one, cannot be used.
func checkFolder(realRoot, path string) string {
	resolved, existing, err := resolve(path)
	switch {
	case err != nil:
		return unresolved
	case !below(realRoot, resolved):
		return outsideRoot
	case !writable(existing):
		return notWritable
	}
	return ""
}

// checkWorktreeDir says why dir is not taken for the clones of pattern.
func checkWorktreeDir(root, pattern, dir string) string {
	realRoot, reason := checkPrefix(root, pattern)
	if reason == outsideRoot {
		return "the clones do not lie below root"
	}
	if reason != "" {
		return reason
	}
	for _, clone := range existingClones(pattern) {
		if reason := checkFolder(realRoot, filepath.Join(clone, dir)); reason != "" {
			return reason
		}
	}
	return ""
}

// within checks that path, a clone or a folder in one, lies below the root
// that bounds p; without one it does.
func (p places) within(path string) error {
	if p.root == "" {
		return nil
	}
	root, err := filepath.EvalSymlinks(p.root)
	if err != nil {
		return err
	}
	resolved, _, err := resolve(path)
	if err != nil {
		return err
	}
	if !below(root, resolved) {
		return errors.New(path + " does not lie below root")
	}
	return nil
}

// announce registers the worker again after each change of its settings or of
// its kept worktrees, until the dispatcher takes it, and says what is left at paths that no longer count. logged are the
// paths in force at the start.
func (w *Worker) announce(ctx context.Context, logged places) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.settings.changed:
		}
		for {
			if now := w.inForce().places; !now.same(logged) {
				w.logLeft(ctx, now, false)
				logged = now
			}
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
