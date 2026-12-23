// The settings on the web listener (ADR 0010, docs/read.md): a signed-in person
// reads and changes the cost limit of the day and the schedules of the slots.
// A change is that of partition settings, with the rights of the roles instead
// of those of the machine: admin every one of these settings, operator only the
// schedules of their own workers.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

var (
	errSettingChanged = errors.New("the setting changed since")
	errNothingToClear = errors.New("there is nothing to remove")
	errNoWorker       = errors.New("there is no such worker")
	// errShape: a number of the body does not fit its field.
	errShape = errors.New("the value has another shape")
)

// maySee reports whether a person reads, and with a role changes, a setting:
// an admin the cost limit and every schedule, everyone else the schedules of
// their own workers.
func maySee(account webauth.Account, user string, scope store.SettingScope, name string) bool {
	admin := slices.Contains(account.Roles, webauth.RoleAdmin)
	switch {
	case name == protocol.SettingCostLimit && scope == (store.SettingScope{}):
		return admin
	case name == protocol.SettingSchedule && scope.Worker != "":
		return admin || scope.User == user
	}
	return false
}

// mayChange reports whether a person changes a setting. Without a role a person
// changes nothing.
func mayChange(account webauth.Account, user string, scope store.SettingScope, name string) bool {
	hasRole := slices.Contains(account.Roles, webauth.RoleAdmin) || slices.Contains(account.Roles, webauth.RoleOperator)
	return hasRole && maySee(account, user, scope, name)
}

func asSetting(set store.ChangedSetting) protocol.Setting {
	return protocol.Setting{
		Name: set.Name, User: set.Scope.User, Worker: set.Scope.Worker,
		Revision: set.Revision, Value: set.Value, By: set.By, At: &set.At,
	}
}

// settingsHandler serves GET /v1/settings: the settings the person may see that
// the store holds.
func (s *Server) settingsHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reader, account, ok := s.person(w, r, verifier)
		if !ok {
			return
		}
		all, err := s.store.ChangedSettings(r.Context())
		if err != nil {
			s.internal(w, r, err)
			return
		}
		out := protocol.Settings{Version: protocol.ReadVersion, Settings: []protocol.Setting{}}
		for _, set := range all {
			if maySee(account, reader.User, set.Scope, set.Name) {
				out.Settings = append(out.Settings, asSetting(set))
			}
		}
		recordOf(r.Context()).set(func(r *record) { r.outcome = "ok" })
		writeJSON(w, http.StatusOK, out)
	}
}

// currentSetting is a setting as it is now; one the store never held has
// revision 0 and no value.
func (s *Server) currentSetting(ctx context.Context, scope store.SettingScope, name string) (protocol.Setting, error) {
	all, err := s.store.ChangedSettings(ctx)
	if err != nil {
		return protocol.Setting{}, err
	}
	for _, set := range all {
		if set.Scope == scope && set.Name == name {
			return asSetting(set), nil
		}
	}
	return protocol.Setting{Name: name, User: scope.User, Worker: scope.Worker, Value: json.RawMessage("null")}, nil
}

// settingValue checks the value of a change as the command of the setting does
// and returns what is stored.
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
func (s *Server) changeSettingHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reader, account, ok := s.person(w, r, verifier)
		if !ok {
			return
		}
		rec := recordOf(r.Context())
		refuse := func(status int, code string) {
			rec.set(func(r *record) { r.outcome = code })
			httpError(w, status, code)
		}
		if !slices.Contains(account.Roles, webauth.RoleOperator) && !slices.Contains(account.Roles, webauth.RoleAdmin) {
			refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
			refuse(http.StatusUnsupportedMediaType, protocol.RefusedInvalid)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, protocol.MaxSettingBytes))
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			refuse(http.StatusRequestEntityTooLarge, protocol.RefusedTooLarge)
			return
		}
		var change protocol.SettingChange
		if err == nil {
			change, err = protocol.DecodeSettingChange(body)
		}
		if err != nil {
			refuse(http.StatusBadRequest, protocol.RefusedInvalid)
			return
		}
		scope := store.SettingScope{User: change.User, Worker: change.Worker}
		// Before anything is read, so that the answer says nothing about what
		// belongs to others.
		if !mayChange(account, reader.User, scope, change.Name) {
			refuse(http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		value, err := settingValue(change.Name, change.Value)
		if errors.Is(err, errShape) {
			refuse(http.StatusBadRequest, protocol.RefusedInvalid)
			return
		}
		if err != nil {
			// The message is that of the check of the command.
			rec.set(func(r *record) { r.outcome = protocol.RefusedInvalidValue })
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": protocol.RefusedInvalidValue, "message": err.Error(),
			})
			return
		}
		_, err = s.store.SetSetting(r.Context(), scope, change.Name, value, reader.User,
			func(ctx context.Context, tx store.Tx, old json.RawMessage) error {
				if scope.Worker != "" {
					exists, err := s.store.WorkerExistsTx(ctx, tx, scope.User, scope.Worker)
					if err != nil {
						return err
					}
					if !exists {
						return errNoWorker
					}
				}
				revision, err := s.store.SettingRevisionTx(ctx, tx, scope, change.Name)
				switch {
				case err != nil:
					return err
				case revision != change.Revision:
					return errSettingChanged
				// As with the commands, a store without the setting stays
				// without it, so that an import is still possible.
				case old == nil && string(value) == "null":
					return errNothingToClear
				}
				return nil
			})
		conflict := errors.Is(err, errSettingChanged)
		switch {
		case errors.Is(err, errNoWorker):
			refuse(http.StatusNotFound, protocol.RefusedNoWorker)
			return
		case err != nil && !conflict && !errors.Is(err, errNothingToClear):
			s.internal(w, r, err)
			return
		}
		current, err := s.currentSetting(r.Context(), scope, change.Name)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		if conflict {
			rec.set(func(r *record) { r.outcome = protocol.RefusedChangedSince })
			writeJSON(w, http.StatusConflict, protocol.SettingConflict{
				Error: protocol.RefusedChangedSince, Version: protocol.ReadVersion, Setting: current,
			})
			return
		}
		rec.set(func(r *record) { r.outcome = "ok" })
		writeJSON(w, http.StatusOK, protocol.SettingChangeResponse{Version: protocol.ReadVersion, Setting: current})
	}
}
