// GET /v1/limits (docs/read.md, "Limits"): what the pages Flows and Tasks and
// backup of the web app show. It changes nothing.

package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
)

// SetBy is who set a key of a setting of the instance.
type SetBy struct {
	By string
	At time.Time
}

// KeySetters are the keys a setting of the instance holds, with their values as
// text and who set each: who changed a key last, not who changed another one.
func KeySetters(ctx context.Context, s *store.Store, name string,
	valuesOf func(json.RawMessage) (map[string]string, error)) (map[string]string, map[string]SetBy, error) {
	history, err := s.InstanceSettingHistory(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	return keySettersOf(name, history, valuesOf)
}

// keySettersOf does the same from the changes of a setting, the oldest first.
func keySettersOf(name string, history []store.SettingChange,
	valuesOf func(json.RawMessage) (map[string]string, error)) (map[string]string, map[string]SetBy, error) {
	values, setBy := map[string]string{}, map[string]SetBy{}
	for _, c := range history {
		next, err := valuesOf(c.Value)
		if err != nil {
			return nil, nil, fmt.Errorf("setting %s: %w", name, err)
		}
		for key, v := range next {
			if old, had := values[key]; !had || old != v {
				setBy[key] = SetBy{By: c.By, At: c.At}
			}
		}
		values = next
	}
	return values, setBy, nil
}

// limitsHandler serves GET /v1/limits to those who may read these settings.
func (s *storedSettings) limitsHandler(verifier *webauth.Verifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, account, ok := s.callers.person(w, r, verifier)
		if !ok {
			return
		}
		rec := recordOf(r.Context())
		if !mayWrite(account) {
			rec.set(func(r *record) { r.outcome = protocol.RefusedNoRight })
			httpError(w, http.StatusForbidden, protocol.RefusedNoRight)
			return
		}
		out, err := s.readLimits(r.Context())
		if err != nil {
			s.callers.internal(w, r, err)
			return
		}
		out.MayChange = isAdmin(account)
		rec.set(func(r *record) { r.outcome = "ok" })
		writeJSON(w, http.StatusOK, out)
	}
}

func (s *storedSettings) readLimits(ctx context.Context) (protocol.ReadLimits, error) {
	out := protocol.ReadLimits{Version: protocol.ReadVersion,
		Policies: []protocol.ReadLimitSubject{}, Tasks: []protocol.ReadLimitSubject{}}
	all, err := s.store.ChangedSettings(ctx)
	if err != nil {
		return out, err
	}
	current := map[string]store.ChangedSetting{}
	for _, set := range all {
		if set.Scope == (store.SettingScope{}) {
			current[set.Name] = set
		}
	}
	subject := func(name, title string, keys []protocol.ReadLimitKey,
		valuesOf func(json.RawMessage) (map[string]string, error)) (protocol.ReadLimitSubject, error) {
		sub := protocol.ReadLimitSubject{Name: name, Title: title, Value: json.RawMessage("null"), Keys: keys}
		if set, ok := current[name]; ok {
			sub.Revision, sub.Value = set.Revision, set.Value
		}
		history, err := s.store.SettingHistory(ctx, store.SettingScope{}, name)
		if err != nil {
			return sub, err
		}
		_, setBy, err := keySettersOf(name, history, valuesOf)
		if err != nil {
			return sub, err
		}
		values, err := valuesOf(sub.Value)
		if err != nil {
			return sub, fmt.Errorf("setting %s: %w", name, err)
		}
		for i := range sub.Keys {
			if _, ok := values[sub.Keys[i].Key]; ok {
				by := setBy[sub.Keys[i].Key]
				sub.Keys[i].By, sub.Keys[i].At = by.By, &by.At
			}
		}
		return sub, nil
	}
	file := s.repositories()
	for _, policy := range file.PolicyNames() {
		flowName, keys := file.FlowLimitFields(policy)
		sub, err := subject(protocol.FlowSetting(policy), policy, keys, FlowLimitValuesOf)
		if err != nil {
			return out, err
		}
		sub.Flow = flowName
		out.Policies = append(out.Policies, sub)
	}
	for _, kind := range config.TaskKinds() {
		sub, err := subject(protocol.TaskSetting(kind), kind, config.TaskLimitFields(kind), TaskLimitValuesOf)
		if err != nil {
			return out, err
		}
		out.Tasks = append(out.Tasks, sub)
	}
	if out.Backup, err = subject(protocol.SettingBackup, "backup", config.BackupTimeFields(), BackupTimeValuesOf); err != nil {
		return out, err
	}
	out.BackupCommand, err = s.backupCommand(ctx)
	return out, err
}

// FlowLimitValuesOf are the keys a value of the setting of a policy sets.
func FlowLimitValuesOf(value json.RawMessage) (map[string]string, error) {
	l, err := config.ParseFlowLimits(value)
	if err != nil || l == nil {
		return map[string]string{}, err
	}
	return config.LimitValues(*l), nil
}

// TaskLimitValuesOf does the same for a kind of task.
func TaskLimitValuesOf(value json.RawMessage) (map[string]string, error) {
	l, err := config.ParseTaskLimits(value)
	if err != nil || l == nil {
		return map[string]string{}, err
	}
	return config.TaskLimitValues(*l), nil
}

// BackupTimeValuesOf does the same for the backup.
func BackupTimeValuesOf(value json.RawMessage) (map[string]string, error) {
	t, err := config.ParseBackupTimes(value)
	if err != nil || t == nil {
		return map[string]string{}, err
	}
	return config.BackupTimeValues(*t), nil
}
