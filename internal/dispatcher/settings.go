// The settings on the web listener (ADR 0010, docs/read.md): a signed-in person
// reads and changes the cost limit of the day, the schedules of the slots, the
// settings of the workers, the labels of the instance and the repositories. A change is that of partition
// settings, with the rights of the roles instead of those of the machine: admin
// every one of these settings and the defaults of the workers, operator only
// reads the limits of the flows and kinds of task and the times of the backup, and changes the schedules and settings of their own workers
// and, of their own repositories, what is not the base or the user.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

var (
	errSettingChanged = errors.New("the setting changed since")
	errNothingToClear = errors.New("there is nothing to remove")
	errNoWorker       = errors.New("there is no such worker")
	errNoRight        = errors.New("the person may not make this change")
	// errShape: a number of the body does not fit its field.
	errShape = errors.New("the value has another shape")
)

// settingStore is what the settings are read from and written to; *store.Store
// is one.
type settingStore interface {
	ChangedSettings(ctx context.Context) ([]store.ChangedSetting, error)
	SettingHistory(ctx context.Context, scope store.SettingScope, name string) ([]store.SettingChange, error)
	SettingRevisionTx(ctx context.Context, tx store.Tx, scope store.SettingScope, name string) (int64, error)
	SetSetting(ctx context.Context, scope store.SettingScope, name string, value json.RawMessage, by string, check store.SettingCheck) (changed bool, err error)
	WorkerExistsTx(ctx context.Context, tx store.Tx, user, worker string) (bool, error)
	WorkerActiveTx(ctx context.Context, tx store.Tx, user, worker string) (bool, error)
	WorkerSettings(ctx context.Context, user, worker string) (store.WorkerSettings, error)
	PromptVersions(ctx context.Context, role string) (map[string][]store.PromptVersion, error)
	SetPrompt(ctx context.Context, role string, text *string, builtIn, by string, check store.SettingCheck) error
}

// storedSettings answers for the settings and the prompts the store holds,
// changes them for a person, and sends a worker its own.
type storedSettings struct {
	callers      *callers
	store        settingStore
	repositories func() ReadRepositories
	flows        *flow.Registry
	log          *slog.Logger
	// changeLabel, changeRepository and removeRepository each check and write
	// in one transaction.
	changeLabel func(ctx context.Context, name string, value json.RawMessage, by string,
		guard func(ctx context.Context, tx store.Tx) error) (changed bool, err error)
	changeRepository func(ctx context.Context, repo, by string,
		edit func(ctx context.Context, tx store.Tx, r *config.Repo, exists bool) error) (changed bool, after config.Repo, err error)
	removeRepository func(ctx context.Context, repo, by string, guard func(ctx context.Context, tx store.Tx) error) error
	// backupCommand says whether a worker has a command for the backup.
	backupCommand func(ctx context.Context) (*bool, error)
}

// maySee reports whether a person reads, and with a role changes, a setting.
// owner is the user of the worker or of the repository it is of, empty for a
// setting of the instance. An admin sees every one, everyone else those they
// own.
func maySee(account webauth.Account, user, owner string, scope store.SettingScope, name string) bool {
	admin := isAdmin(account)
	switch {
	case scope == (store.SettingScope{}) && ofInstanceLimits(name):
		// An operator reads them; only an admin changes them.
		return mayWrite(account)
	case scope == (store.SettingScope{}):
		return admin && (name == protocol.SettingCostLimit || name == protocol.SettingWorkerDefaults ||
			name == protocol.SettingAcceptLabel || name == protocol.SettingSkipLabels)
	case (name == protocol.SettingSchedule || name == protocol.SettingWorker) && scope.Worker != "",
		name == protocol.SettingRepository && scope.Repo != "":
		return admin || owner == user
	}
	return false
}

// ofInstanceLimits reports whether a setting of the instance holds limits of a
// policy of flows or of a kind of task, or the times of the backup.
func ofInstanceLimits(name string) bool {
	return strings.HasPrefix(name, protocol.SettingFlowPrefix) || strings.HasPrefix(name, protocol.SettingTaskPrefix) ||
		name == protocol.SettingBackup
}

// mayChangeNamed reports whether the role of a person allows a change of the
// setting, as far as its name and scope say. Of a repository only the store
// says whose it is.
func mayChangeNamed(account webauth.Account, user string, scope store.SettingScope, name string) bool {
	if ofInstanceLimits(name) && !isAdmin(account) {
		return false
	}
	return name == protocol.SettingRepository || maySee(account, user, scope.User, scope, name)
}

func isAdmin(account webauth.Account) bool { return slices.Contains(account.Roles, webauth.RoleAdmin) }

// mayWrite reports whether a person has a role that changes anything.
func mayWrite(account webauth.Account) bool {
	return isAdmin(account) || slices.Contains(account.Roles, webauth.RoleOperator)
}

// ownerOf is the user a setting belongs to, as maySee takes it.
func ownerOf(set store.Setting) (string, error) {
	if set.Scope.Repo == "" || set.Name != protocol.SettingRepository {
		return set.Scope.User, nil
	}
	var v struct {
		User string `json:"user"`
	}
	if err := json.Unmarshal(set.Value, &v); err != nil {
		return "", fmt.Errorf("setting %s of %s: %w", set.Name, set.Scope.Repo, err)
	}
	return v.User, nil
}

func asSetting(set store.ChangedSetting) protocol.Setting {
	value := set.Value
	if set.Scope.Repo != "" && set.Name == protocol.SettingRepository {
		value = config.DropRemovedKeys(value)
	}
	if strings.HasPrefix(set.Name, protocol.SettingFlowPrefix) {
		value = config.DropRemovedLimits(value)
	}
	if set.Name == protocol.SettingWorkerDefaults || set.Name == protocol.SettingWorker {
		value = knownWorkerValues(value)
	}
	return protocol.Setting{
		Name: set.Name, Repo: set.Scope.Repo, User: set.Scope.User, Worker: set.Scope.Worker,
		Revision: set.Revision, Value: value, By: set.By, At: &set.At,
	}
}

// settingsHandler serves GET /v1/settings: the settings the person may see that
// the store holds.
func (s *storedSettings) settingsHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reader, account, ok := s.callers.person(w, r, verifier)
		if !ok {
			return
		}
		all, err := s.store.ChangedSettings(r.Context())
		if err != nil {
			s.callers.internal(w, r, err)
			return
		}
		out := protocol.Settings{Version: protocol.ReadVersion, Settings: []protocol.ListedSetting{}}
		for _, set := range all {
			owner, err := ownerOf(set.Setting)
			if err != nil {
				s.callers.internal(w, r, err)
				return
			}
			if maySee(account, reader.User, owner, set.Scope, set.Name) {
				listed := protocol.ListedSetting{Setting: asSetting(set)}
				if listed.LeanSessionsSet, err = s.leanSessionsSet(r.Context(), set); err != nil {
					s.callers.internal(w, r, err)
					return
				}
				out.Settings = append(out.Settings, listed)
			}
		}
		recordOf(r.Context()).set(func(r *record) { r.outcome = "ok" })
		writeJSON(w, http.StatusOK, out)
	}
}

// leanSessionsSet is who set lean_sessions of the settings of a worker or of
// the defaults, nil for another setting and when the key is not set.
func (s *storedSettings) leanSessionsSet(ctx context.Context, set store.ChangedSetting) (*protocol.KeySet, error) {
	if set.Name != protocol.SettingWorkerDefaults && set.Name != protocol.SettingWorker {
		return nil, nil
	}
	values, err := workerKeyValuesOf(set.Value)
	if err != nil {
		return nil, fmt.Errorf("setting %s: %w", set.Name, err)
	}
	if _, ok := values[protocol.SettingLeanSessions]; !ok {
		return nil, nil
	}
	history, err := s.store.SettingHistory(ctx, set.Scope, set.Name)
	if err != nil {
		return nil, err
	}
	_, setBy, err := keySettersOf(set.Name, history, workerKeyValuesOf)
	if err != nil {
		return nil, err
	}
	by := setBy[protocol.SettingLeanSessions]
	return &protocol.KeySet{By: by.By, At: by.At}, nil
}

// workerKeyValuesOf are the values of the keys of a value of the settings of
// workers that say who set them: lean_sessions only.
func workerKeyValuesOf(value json.RawMessage) (map[string]string, error) {
	var v *protocol.WorkerValues
	if err := json.Unmarshal(value, &v); err != nil || v == nil || v.LeanSessions == nil {
		return map[string]string{}, err
	}
	return map[string]string{protocol.SettingLeanSessions: strconv.FormatBool(*v.LeanSessions)}, nil
}

// currentSetting is a setting as it is now; one the store never held has
// revision 0 and no value.
func (s *storedSettings) currentSetting(ctx context.Context, scope store.SettingScope, name string) (protocol.Setting, error) {
	all, err := s.store.ChangedSettings(ctx)
	if err != nil {
		return protocol.Setting{}, err
	}
	for _, set := range all {
		// A repository is named without regard to case.
		if strings.EqualFold(set.Scope.Repo, scope.Repo) && set.Scope.User == scope.User &&
			set.Scope.Worker == scope.Worker && set.Name == name {
			return asSetting(set), nil
		}
	}
	return protocol.Setting{
		Name: name, Repo: scope.Repo, User: scope.User, Worker: scope.Worker, Value: json.RawMessage("null"),
	}, nil
}

// settingValue checks the value of a change of the cost limit, a schedule or the
// settings of workers as the command of the setting does and returns what is
// stored.
func settingValue(name string, raw json.RawMessage) (json.RawMessage, error) {
	null := json.RawMessage("null")
	switch name {
	case protocol.SettingCostLimit:
		var v *struct {
			USD      float64 `json:"usd"`
			TimeZone string  `json:"time_zone"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, errShape
		}
		if v == nil {
			return null, nil
		}
		limit := config.DailyCostLimit{USD: v.USD, TimeZone: v.TimeZone}
		if err := limit.Check(); err != nil {
			return nil, err
		}
		return store.CostLimitValue(limit.USD, limit.Location.String())
	case protocol.SettingWorkerDefaults, protocol.SettingWorker:
		var v *protocol.WorkerValues
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, errShape
		}
		if v == nil {
			return null, nil
		}
		if err := config.CheckWorkerValues(*v); err != nil {
			return nil, err
		}
		return json.Marshal(v)
	default:
		var v *config.WorkerSchedule
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, errShape
		}
		if v == nil {
			return null, nil
		}
		if err := v.Check(); err != nil {
			return nil, err
		}
		return store.ScheduleValue(*v)
	}
}

// changeSettingHandler serves POST /v1/settings.
func (s *storedSettings) changeSettingHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, ok := s.callers.write(w, r, verifier)
		if !ok {
			return
		}
		reader, account := q.reader, q.account
		if !mayWrite(account) {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		change, ok := decodeBodyUpTo(q, protocol.MaxSettingBytes, protocol.DecodeSettingChange)
		if !ok {
			return
		}
		scope := store.SettingScope{Repo: change.Repo, User: change.User, Worker: change.Worker}
		// Before anything is read, so that the answer says nothing about what
		// belongs to others. Whose a repository is, only the store says: that
		// is checked where it is changed.
		if !mayChangeNamed(account, reader.User, scope, change.Name) {
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		err := s.makeSettingChange(r.Context(), account, reader.User, scope, change)
		var refused refusedValue
		conflict := errors.Is(err, errSettingChanged)
		switch {
		case errors.Is(err, errShape):
			q.refuse(http.StatusBadRequest, protocol.RefusedInvalid)
			return
		case errors.Is(err, errNoRight):
			q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		case errors.Is(err, errNoWorker):
			q.refuse(http.StatusNotFound, protocol.RefusedNoWorker)
			return
		case errors.As(err, &refused):
			// The message is that of the check of the command.
			q.refuseValue(refused)
			return
		case err != nil && !conflict && !errors.Is(err, errNothingToClear):
			s.callers.internal(w, r, err)
			return
		}
		current, err := s.currentSetting(r.Context(), scope, change.Name)
		if err != nil {
			s.callers.internal(w, r, err)
			return
		}
		if conflict {
			// A repository may have another user by now.
			if change.Name == protocol.SettingRepository && !isAdmin(account) {
				owner, err := ownerOf(store.Setting{Scope: scope, Name: change.Name, Value: current.Value})
				if err != nil {
					s.callers.internal(w, r, err)
					return
				}
				if owner != reader.User {
					q.refuse(http.StatusForbidden, protocol.RefusedNoRight)
					return
				}
			}
			recordOf(r.Context()).set(func(r *record) { r.outcome = protocol.RefusedChangedSince })
			writeJSON(w, http.StatusConflict, protocol.SettingConflict{
				Error: protocol.RefusedChangedSince, Version: protocol.ReadVersion, Setting: current,
			})
			return
		}
		q.done("", protocol.SettingChangeResponse{Version: protocol.ReadVersion, Setting: current})
	}
}

// makeSettingChange makes the change of the setting it names.
func (s *storedSettings) makeSettingChange(ctx context.Context, account webauth.Account, user string, scope store.SettingScope,
	change protocol.SettingChange) error {
	policy, _ := protocol.FlowSettingPolicy(change.Name)
	kind, _ := protocol.TaskSettingKind(change.Name)
	switch change.Name {
	case protocol.FlowSetting(policy):
		return s.changeFlowSetting(ctx, user, policy, change)
	case protocol.TaskSetting(kind):
		return s.changeTaskSetting(ctx, user, kind, change)
	case protocol.SettingBackup:
		return s.changeBackupSetting(ctx, user, change)
	case protocol.SettingRepository:
		return s.changeRepositorySetting(ctx, account, user, change)
	case protocol.SettingAcceptLabel, protocol.SettingSkipLabels:
		_, err := s.changeLabel(ctx, change.Name, change.Value, user,
			func(ctx context.Context, tx store.Tx) error { return s.fromRevision(ctx, tx, scope, change) })
		return err
	}
	return s.changeValueSetting(ctx, user, scope, change)
}

// fromRevision refuses a change that was not made from the state the setting
// is in. In the transaction of the change that holds until it is written.
func (s *storedSettings) fromRevision(ctx context.Context, tx store.Tx, scope store.SettingScope, change protocol.SettingChange) error {
	revision, err := s.store.SettingRevisionTx(ctx, tx, scope, change.Name)
	if err == nil && revision != change.Revision {
		err = errSettingChanged
	}
	return err
}

// changeValueSetting changes the cost limit, a schedule or the settings of
// workers.
func (s *storedSettings) changeValueSetting(ctx context.Context, by string, scope store.SettingScope, change protocol.SettingChange) error {
	value, err := settingValue(change.Name, change.Value)
	if errors.Is(err, errShape) {
		return err
	}
	if err != nil {
		return refusedValue{err}
	}
	_, err = s.store.SetSetting(ctx, scope, change.Name, value, by,
		func(ctx context.Context, tx store.Tx, old json.RawMessage) error {
			if scope.Worker != "" {
				// A removed worker gets no setting again; one that is
				// left of a revoked token can still be cleared.
				exists, err := s.store.WorkerExistsTx(ctx, tx, scope.User, scope.Worker)
				if err == nil && exists && string(value) != "null" {
					exists, err = s.store.WorkerActiveTx(ctx, tx, scope.User, scope.Worker)
				}
				if err != nil {
					return err
				}
				if !exists {
					return errNoWorker
				}
			}
			if err := s.fromRevision(ctx, tx, scope, change); err != nil {
				return err
			}
			// As with the commands, a store without the setting stays without
			// it, so that an import is still possible.
			if old == nil && string(value) == "null" {
				return errNothingToClear
			}
			return nil
		})
	return err
}

// changeFlowSetting replaces the limits of a policy (ADR 0018); null sets every
// key back to its default.
func (s *storedSettings) changeFlowSetting(ctx context.Context, by, policy string, change protocol.SettingChange) error {
	limits, err := config.ParseFlowLimits(change.Value)
	if err != nil {
		return errShape
	}
	if limits == nil {
		return s.replaceLimits(ctx, by, change, nil, true)
	}
	if err := s.repositories().CheckFlowLimits(policy, *limits); err != nil {
		return refusedValue{err}
	}
	return s.replaceLimits(ctx, by, change, limits, len(config.LimitValues(*limits)) == 0)
}

// changeTaskSetting replaces the limits of a kind of task as changeFlowSetting
// does those of a policy.
func (s *storedSettings) changeTaskSetting(ctx context.Context, by, kind string, change protocol.SettingChange) error {
	limits, err := config.ParseTaskLimits(change.Value)
	if err != nil {
		return errShape
	}
	if limits == nil {
		return s.replaceLimits(ctx, by, change, nil, true)
	}
	if err := config.CheckTaskLimits(kind, *limits); err != nil {
		return refusedValue{err}
	}
	return s.replaceLimits(ctx, by, change, limits, len(config.TaskLimitValues(*limits)) == 0)
}

// changeBackupSetting replaces the times of the backup; null takes all out.
func (s *storedSettings) changeBackupSetting(ctx context.Context, by string, change protocol.SettingChange) error {
	times, err := config.ParseBackupTimes(change.Value)
	if err != nil {
		return errShape
	}
	if times == nil {
		return s.replaceLimits(ctx, by, change, nil, true)
	}
	if err := config.CheckBackupTimes(*times); err != nil {
		return refusedValue{err}
	}
	return s.replaceLimits(ctx, by, change, times, len(config.BackupTimeValues(*times)) == 0)
}

// replaceLimits writes value, nil for null, as the setting of the instance that
// change names. empty says that it sets no key.
func (s *storedSettings) replaceLimits(ctx context.Context, by string, change protocol.SettingChange, value any, empty bool) error {
	data := json.RawMessage("null")
	if value != nil {
		var err error
		if data, err = json.Marshal(value); err != nil {
			return err
		}
	}
	scope := store.SettingScope{}
	_, err := s.store.SetSetting(ctx, scope, change.Name, data, by,
		func(ctx context.Context, tx store.Tx, old json.RawMessage) error {
			if err := s.fromRevision(ctx, tx, scope, change); err != nil {
				return err
			}
			// A store without the setting stays without it, so that an import
			// is still possible.
			if old == nil && empty {
				return errNothingToClear
			}
			return nil
		})
	return err
}

// changeRepositorySetting adds or changes a repository (ADR 0010). Only an
// admin adds one, changes its base, user or sandbox mark and, with the value null, removes
// it; its user changes the rest. A new one starts switched off.
func (s *storedSettings) changeRepositorySetting(ctx context.Context, account webauth.Account, user string, change protocol.SettingChange) error {
	if string(change.Value) == "null" {
		if !isAdmin(account) {
			return errNoRight
		}
		err := s.removeRepository(ctx, change.Repo, user, func(ctx context.Context, tx store.Tx) error {
			return s.fromRevision(ctx, tx, store.SettingScope{Repo: change.Repo}, change)
		})
		// As with the other settings, removing what is not there is done.
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	var v storedRepository
	if err := json.Unmarshal(change.Value, &v); err != nil {
		return errShape
	}
	_, _, err := s.changeRepository(ctx, change.Repo, user,
		func(ctx context.Context, tx store.Tx, r *config.Repo, exists bool) error {
			admin := isAdmin(account)
			// Whose it is first, so that the answer says nothing about what
			// belongs to others.
			if !admin && (!exists || r.User != user) {
				return errNoRight
			}
			if err := s.fromRevision(ctx, tx, store.SettingScope{Repo: change.Repo}, change); err != nil {
				return err
			}
			if !admin && (v.Base != r.Base || v.User != r.User || v.Sandbox != r.Sandbox) {
				return errNoRight
			}
			if !exists && v.On {
				return refusedValue{fmt.Errorf("repository %s: a new repository starts switched off", r.Repo)}
			}
			name := r.Repo
			*r = v.Repo
			r.Repo, r.Off = name, !v.On
			return nil
		})
	return err
}
