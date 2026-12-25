// The settings of the changeover of a repository to the names partition:<action>
// of its labels (#600): the labels on GitHub are changed by the command.

package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/store"
)

// ErrChangeoverEnded refuses a change of the names once only the new ones count.
var ErrChangeoverEnded = errors.New("the changeover of the labels has ended")

// Changeover is what the store holds of the changeover of a repository.
type Changeover struct {
	// Repo is the spelling of the store.
	Repo string
	// Ended says that the old names no longer count.
	Ended bool
	// AcceptLabel and PlanLabel are the names a changeover sets for the
	// repository; empty leaves the setting as it is.
	AcceptLabel, PlanLabel string
}

// changeoverOf is the Changeover of r, to the old names with back. The accept
// label it goes by may be that of the instance, which stays: the repository
// gets its own. The plan label is that of the repository only; the default has
// no setting.
func changeoverOf(r config.Repo, instance *string, back bool) Changeover {
	c := Changeover{Repo: r.Repo, Ended: r.OldLabelsEnded}
	accept := config.DefaultAcceptLabel
	if instance != nil {
		accept = *instance
	}
	if r.AcceptLabel != nil {
		accept = *r.AcceptLabel
	}
	c.AcceptLabel, _ = config.OtherName(accept, back)
	if r.PlanLabel != nil {
		c.PlanLabel, _ = config.OtherName(*r.PlanLabel, back)
	}
	return c
}

// ReadChangeover returns what a changeover of the repository, with back to the
// old names, would set. A repository the store does not hold is
// store.ErrNotFound.
func ReadChangeover(ctx context.Context, s *store.Store, repo string, back bool) (Changeover, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return Changeover{}, err
	}
	stored, err := DecodeRepositories(settings)
	if err != nil {
		return Changeover{}, err
	}
	i := slices.IndexFunc(stored.Repos, func(r config.Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 {
		return Changeover{}, fmt.Errorf("repository %s is not in the store; add it with partition settings repo add: %w", repo, store.ErrNotFound)
	}
	return changeoverOf(stored.Repos[i], stored.AcceptLabel, back), nil
}

// SetChangeoverLabels sets accept_label and plan_label of the repository to the
// names of its changeover, with back to the old ones, where they have the other
// name. Once the changeover has ended it refuses to go back; the new names mean
// the same then as the old ones did.
func SetChangeoverLabels(ctx context.Context, s *store.Store, repo, by string, back bool) (bool, error) {
	changed, _, err := changeRepository(ctx, s, repo, by, func(ctx context.Context, tx store.Tx, r *config.Repo, exists bool) error {
		if !exists {
			return fmt.Errorf("repository %s is not in the store: %w", repo, store.ErrNotFound)
		}
		settings, err := s.SettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		stored, err := DecodeRepositories(settings)
		if err != nil {
			return err
		}
		c := changeoverOf(*r, stored.AcceptLabel, back)
		if c.Ended && back {
			return ErrChangeoverEnded
		}
		if c.AcceptLabel != "" {
			r.AcceptLabel = &c.AcceptLabel
		}
		if c.PlanLabel != "" {
			r.PlanLabel = &c.PlanLabel
		}
		return nil
	})
	return changed, err
}

// EndChangeover lets only the new names of the labels count in the repository.
func EndChangeover(ctx context.Context, s *store.Store, repo, by string) (bool, error) {
	changed, _, err := ChangeRepository(ctx, s, repo, by, func(r *config.Repo, exists bool) error {
		if !exists {
			return fmt.Errorf("repository %s is not in the store: %w", repo, store.ErrNotFound)
		}
		r.OldLabelsEnded = true
		return nil
	})
	return changed, err
}
