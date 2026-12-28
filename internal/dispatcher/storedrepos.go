// The repositories and the labels of the instance are settings of the store
// (ADR 0010). Here they are read as the configuration takes them, followed by a
// running dispatcher, and changed with the checks of config check.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// The settings of the repositories: SettingRepository is of a repository, the
// labels are of the instance.
const (
	SettingRepository  = protocol.SettingRepository
	SettingAcceptLabel = protocol.SettingAcceptLabel
	SettingSkipLabels  = protocol.SettingSkipLabels
)

// storedRepository is the value of SettingRepository.
type storedRepository struct {
	On bool `json:"on"`
	config.Repo
}

// RepositorySetting is the setting that holds r.
func RepositorySetting(r config.Repo) (store.Setting, error) {
	value, err := json.Marshal(storedRepository{On: !r.Off, Repo: r})
	return store.Setting{Scope: store.SettingScope{Repo: r.Repo}, Name: SettingRepository, Value: value}, err
}

// addFlowLimits puts the setting of a policy into out.
func addFlowLimits(out *config.Stored, set store.Setting) error {
	policy, ok := protocol.FlowSettingPolicy(set.Name)
	var limits *protocol.FlowLimits
	if err := json.Unmarshal(set.Value, &limits); err != nil {
		return fmt.Errorf("setting %s: %w", set.Name, err)
	}
	if ok && limits != nil {
		if out.Limits == nil {
			out.Limits = map[string]protocol.FlowLimits{}
		}
		out.Limits[policy] = *limits
	}
	return nil
}

// addTaskLimits puts the setting of a kind of task into out.
func addTaskLimits(out *config.Stored, set store.Setting) error {
	kind, ok := protocol.TaskSettingKind(set.Name)
	var limits *protocol.TaskLimits
	if err := json.Unmarshal(set.Value, &limits); err != nil {
		return fmt.Errorf("setting %s: %w", set.Name, err)
	}
	if ok && limits != nil {
		if out.Tasks == nil {
			out.Tasks = map[string]protocol.TaskLimits{}
		}
		out.Tasks[kind] = *limits
	}
	return nil
}

// DecodeRepositories is what settings hold of the repositories, labels and
// limits of the flows and kinds of task.
func DecodeRepositories(settings []store.Setting) (config.Stored, error) {
	var out config.Stored
	for _, set := range settings {
		var into any
		var repo storedRepository
		switch {
		case set.Scope.Repo != "" && set.Name == SettingRepository:
			into = &repo
		case set.Scope == (store.SettingScope{}) && set.Name == SettingAcceptLabel:
			into = &out.AcceptLabel
		case set.Scope == (store.SettingScope{}) && set.Name == SettingSkipLabels:
			into = &out.SkipLabels
		case set.Scope == (store.SettingScope{}) && strings.HasPrefix(set.Name, protocol.SettingFlowPrefix):
			if err := addFlowLimits(&out, set); err != nil {
				return config.Stored{}, err
			}
			continue
		case set.Scope == (store.SettingScope{}) && strings.HasPrefix(set.Name, protocol.SettingTaskPrefix):
			if err := addTaskLimits(&out, set); err != nil {
				return config.Stored{}, err
			}
			continue
		default:
			continue
		}
		if err := json.Unmarshal(set.Value, into); err != nil {
			return config.Stored{}, fmt.Errorf("setting %s: %w", strings.TrimSpace(set.Scope.Repo+" "+set.Name), err)
		}
		if into == &repo {
			repo.Repo.Repo, repo.Off = set.Scope.Repo, !repo.On
			out.Repos = append(out.Repos, repo.Repo)
		}
	}
	return out, nil
}

// StoredRepositories follows the repositories of the store for a file: each
// Current asks the store, so a change applies to a running dispatcher.
type StoredRepositories struct {
	store *store.Store
	live  *config.Live
	log   *slog.Logger

	mu sync.Mutex
	// last is what the state was made of; read says that there is one.
	last string
	read bool
	// changed is told the repositories after each change of the store.
	changed func(*config.File)
}

// OnChange makes changed hear the repositories of the store at once and after
// each change, whoever asked for them first. It must not ask for them itself.
func (r *StoredRepositories) OnChange(changed func(*config.File)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.changed = changed
	changed(r.live.Current())
}

// NewStoredRepositories reads the repositories of the store for file.
func NewStoredRepositories(ctx context.Context, s *store.Store, file *config.File, log *slog.Logger) (*StoredRepositories, error) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	r := &StoredRepositories{store: s, live: config.NewLive(file), log: log}
	return r, r.refresh(ctx)
}

func (r *StoredRepositories) refresh(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	settings, err := r.store.Settings(ctx)
	if err != nil {
		return err
	}
	var key strings.Builder
	for _, set := range settings {
		fmt.Fprintf(&key, "%q %q %s\n", set.Scope.Repo, set.Name, set.Value)
	}
	// An unchanged store keeps the state: who compares it sees no change.
	if r.read && key.String() == r.last {
		return nil
	}
	stored, err := DecodeRepositories(settings)
	if err != nil {
		return err
	}
	before := r.live.Current().UnknownNames()
	if err := r.live.Apply(stored); err != nil {
		return err
	}
	// At the start the dispatcher reports them itself.
	if r.read {
		for _, warning := range r.live.Current().UnknownNames() {
			if !slices.Contains(before, warning) {
				r.log.Warn("config: " + warning)
			}
		}
	}
	r.last, r.read = key.String(), true
	if r.changed != nil {
		r.changed(r.live.Current())
	}
	return nil
}

// Current is the file with the repositories of the store. When they cannot be
// read or are refused, those read before stay, and the log says so.
func (r *StoredRepositories) Current() *config.File {
	if err := r.refresh(context.Background()); err != nil {
		r.log.Error("repositories of the store not read; those read before stay", "error", err)
	}
	return r.live.Current()
}

// refusedValue is a change that the checks of a setting refuse, unlike a
// failure to make it.
type refusedValue struct{ error }

func (e refusedValue) Unwrap() error { return e.error }

// ChangeRepository changes a repository of the store with edit, which gets the
// repository as it is, or with exists false a new one that is switched off. The
// checks are those of config check; its user must exist, and a repository is
// only switched on, or keeps being so for another user, once that user has the
// grant. A refused change writes nothing.
func ChangeRepository(ctx context.Context, s *store.Store, repo, by string,
	edit func(r *config.Repo, exists bool) error) (changed bool, after config.Repo, err error) {
	return changeRepository(ctx, s, repo, by, func(_ context.Context, _ store.Tx, r *config.Repo, exists bool) error {
		return edit(r, exists)
	})
}

// changeRepository is ChangeRepository with an edit that reads through tx, the
// transaction of the change.
func changeRepository(ctx context.Context, s *store.Store, repo, by string,
	edit func(ctx context.Context, tx store.Tx, r *config.Repo, exists bool) error) (changed bool, after config.Repo, err error) {
	// Before the lookup: its Unicode folding takes names for one repository
	// that the store holds as two.
	if !config.ValidRepository(repo) {
		return false, after, refusedValue{fmt.Errorf("repository %q is not a repository (owner/name)", repo)}
	}
	changed, err = s.UpdateSetting(ctx, store.SettingScope{Repo: repo}, SettingRepository, by,
		func(ctx context.Context, tx store.Tx, old json.RawMessage) (json.RawMessage, error) {
			settings, err := s.SettingsTx(ctx, tx)
			if err != nil {
				return nil, err
			}
			stored, err := DecodeRepositories(settings)
			if err != nil {
				return nil, err
			}
			i := slices.IndexFunc(stored.Repos, func(r config.Repo) bool { return strings.EqualFold(r.Repo, repo) })
			after = config.Repo{Repo: repo, Off: true}
			if i >= 0 {
				after = stored.Repos[i]
			}
			before := after
			if err := edit(ctx, tx, &after, i >= 0); err != nil {
				return nil, err
			}
			if i >= 0 {
				stored.Repos[i] = after
			} else {
				stored.Repos = append(stored.Repos, after)
			}
			if _, err := new(config.File).WithStored(stored); err != nil {
				return nil, refusedValue{err}
			}
			if err := checkUser(ctx, s, tx, after, before.Off || before.User != after.User); err != nil {
				return nil, err
			}
			set, err := RepositorySetting(after)
			return set.Value, err
		})
	return changed, after, err
}

// openSteps are the steps in which work of a kind has ended, for the removal of
// its repository. A handed-over item whose issue is closed is closed; one that
// is handed over with an open issue is not.
func openSteps() map[store.Kind][]string {
	return map[store.Kind][]string{
		store.KindIssue:   {flow.StepMerged, flow.StepClosed, flow.StepDone},
		store.KindTask:    flow.TaskSteps(),
		store.KindRelease: flow.ReleaseEndSteps(),
	}
}

// RemoveRepository takes a repository out of the store. It must be switched
// off and have no item, task or release in work (ADR 0010); a refusal names
// what is open and writes nothing. Its events and items stay. A repository the
// store does not hold is store.ErrNotFound.
func RemoveRepository(ctx context.Context, s *store.Store, repo, by string) error {
	return removeRepository(ctx, s, repo, by, nil)
}

// removeRepository is RemoveRepository with a guard, which may be nil and reads
// through tx, the transaction of the removal. Its error refuses the removal.
func removeRepository(ctx context.Context, s *store.Store, repo, by string,
	guard func(ctx context.Context, tx store.Tx) error) error {
	if !config.ValidRepository(repo) {
		return refusedValue{fmt.Errorf("repository %q is not a repository (owner/name)", repo)}
	}
	return s.RemoveSetting(ctx, store.SettingScope{Repo: repo}, SettingRepository, by,
		func(ctx context.Context, tx store.Tx, old json.RawMessage) error {
			if guard != nil {
				if err := guard(ctx, tx); err != nil {
					return err
				}
			}
			if old == nil {
				return nil
			}
			var value storedRepository
			if err := json.Unmarshal(old, &value); err != nil {
				return fmt.Errorf("setting %s %s: %w", repo, SettingRepository, err)
			}
			items, err := s.OpenItems(ctx, tx, repo, openSteps())
			if err != nil {
				return err
			}
			var open []string
			if value.On {
				open = append(open, "it is switched on")
			}
			for _, item := range items {
				what := string(item.Kind)
				if item.Kind == store.KindIssue {
					what = "item"
				}
				open = append(open, fmt.Sprintf("%s %d is in work", what, item.Number))
			}
			if len(open) != 0 {
				return refusedValue{fmt.Errorf("repository %s is not removed: %s", repo, strings.Join(open, ", "))}
			}
			return nil
		})
}

// checkUser checks that the user of r exists, and with grant and a repository
// that is switched on, that they have its grant.
func checkUser(ctx context.Context, s *store.Store, tx store.Tx, r config.Repo, grant bool) error {
	exists, err := s.UserExistsTx(ctx, tx, r.User)
	if err != nil {
		return err
	}
	if !exists {
		return refusedValue{fmt.Errorf("repository %s: there is no user %q; add it with partition user create", r.Repo, r.User)}
	}
	if r.Off || !grant {
		return nil
	}
	granted, err := s.GrantedTx(ctx, tx, r.User, r.Repo)
	if err != nil {
		return err
	}
	if !granted {
		return refusedValue{fmt.Errorf("repository %s: it is not switched on before its user has the grant: partition user grant %s %s", r.Repo, r.User, r.Repo)}
	}
	return nil
}

// errNothingToChange keeps a label that is the default out of the store.
var errNothingToChange = errors.New("nothing to change")

// ChangeLabel sets SettingAcceptLabel or SettingSkipLabels of the instance to
// value; JSON null is the default. It is checked with every repository.
func ChangeLabel(ctx context.Context, s *store.Store, name string, value json.RawMessage, by string) (changed bool, err error) {
	return changeLabel(ctx, s, name, value, by, nil)
}

// changeLabel is ChangeLabel with a guard, which may be nil and reads through
// tx, the transaction of the change. Its error refuses the change.
func changeLabel(ctx context.Context, s *store.Store, name string, value json.RawMessage, by string,
	guard func(ctx context.Context, tx store.Tx) error) (changed bool, err error) {
	changed, err = s.UpdateSetting(ctx, store.SettingScope{}, name, by,
		func(ctx context.Context, tx store.Tx, old json.RawMessage) (json.RawMessage, error) {
			if guard != nil {
				if err := guard(ctx, tx); err != nil {
					return nil, err
				}
			}
			// A store without the setting stays without it: an import is still
			// possible then.
			if old == nil && string(value) == "null" {
				return nil, errNothingToChange
			}
			settings, err := s.SettingsTx(ctx, tx)
			if err != nil {
				return nil, err
			}
			settings = slices.DeleteFunc(settings, func(set store.Setting) bool {
				return set.Scope == (store.SettingScope{}) && set.Name == name
			})
			stored, err := DecodeRepositories(append(settings, store.Setting{Name: name, Value: value}))
			if err != nil {
				return nil, err
			}
			if _, err := new(config.File).WithStored(stored); err != nil {
				return nil, refusedValue{err}
			}
			return value, nil
		})
	if errors.Is(err, errNothingToChange) {
		return false, nil
	}
	return changed, err
}

// ImportRepositories writes settings of a partition.yaml, all or none, after
// the checks of a change for those of them that are repositories and labels,
// together with what the store holds.
func ImportRepositories(ctx context.Context, s *store.Store, settings []store.Setting, by string) error {
	imported, err := DecodeRepositories(settings)
	if err != nil {
		return err
	}
	err = s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		if known, err := s.UserExistsTx(ctx, tx, by); err != nil || !known {
			return errors.Join(err, fmt.Errorf("user %q: %w", by, store.ErrNotFound))
		}
		held, err := s.SettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		stored, err := DecodeRepositories(held)
		if err != nil {
			return err
		}
		// What the store holds twice is refused by the import itself.
		for _, r := range imported.Repos {
			if !slices.ContainsFunc(stored.Repos, func(o config.Repo) bool { return strings.EqualFold(o.Repo, r.Repo) }) {
				stored.Repos = append(stored.Repos, r)
			}
		}
		if imported.AcceptLabel != nil {
			stored.AcceptLabel = imported.AcceptLabel
		}
		if imported.SkipLabels != nil {
			stored.SkipLabels = imported.SkipLabels
		}
		if _, err := new(config.File).WithStored(stored); err != nil {
			return err
		}
		for _, r := range imported.Repos {
			if err := checkUser(ctx, s, tx, r, true); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.ImportSettings(ctx, settings, by)
}
