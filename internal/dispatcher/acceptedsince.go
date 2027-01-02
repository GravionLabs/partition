// Since when a repository has its accepted label. One that was set before the
// label was switched on, or before its name was chosen, was no request.

package dispatcher

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/store"
)

// settingHistoryStore reads what the settings of a repository were.
type settingHistoryStore interface {
	// RepositorySettingHistory returns the changes of the setting name of a
	// repository and of the settings of the instance, the oldest first.
	RepositorySettingHistory(ctx context.Context, repo, name string, instance ...string) ([]store.RepositorySettingChange, error)
}

// acceptedSince is the accepted label of a repository by the log of its
// settings, empty for none, and since when it is that one. A repository that is
// switched off keeps its label here, as switching it off takes back no request.
// known is false for a repository whose settings never were in the store.
func acceptedSince(ctx context.Context, s settingHistoryStore, repo string) (label string, since time.Time, known bool, err error) {
	changes, err := s.RepositorySettingHistory(ctx, repo, SettingRepository, SettingAcceptLabel, SettingSkipLabels)
	if err != nil {
		return "", time.Time{}, false, err
	}
	held := map[string]store.Setting{}
	for _, c := range changes {
		known = known || c.Name == SettingRepository
		held[c.Name] = c.Setting
		if string(c.Value) == "null" {
			delete(held, c.Name)
		}
		next, ok := acceptedLabelOf(slices.Collect(maps.Values(held)))
		if ok && !strings.EqualFold(next, label) {
			label, since = next, c.At
		}
	}
	return label, since, known, nil
}

// acceptedLabelOf is the accepted label of the one repository in settings,
// empty without one. ok is false for settings that are refused: those before
// them stay, as StoredRepositories has it.
func acceptedLabelOf(settings []store.Setting) (label string, ok bool) {
	stored, err := DecodeRepositories(settings)
	if err != nil {
		return "", false
	}
	for i := range stored.Repos {
		stored.Repos[i].Off = false
	}
	file, err := new(config.File).WithStored(stored)
	if err != nil {
		return "", false
	}
	for _, r := range file.Repos {
		label = file.AcceptedLabel(r.Repo)
	}
	return label, true
}
