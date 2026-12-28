package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/worker"
)

// takeOverWorkerFile puts the values of a worker.yaml that moved to the store
// into the settings of the worker, all or none.
func takeOverWorkerFile(scope store.SettingScope, path, by string, stdout, stderr io.Writer) int {
	file, err := worker.LoadConfig(path)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	owner := scope.User + "/" + scope.Worker
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		if err := knownWorker(ctx, s, scope); err != nil {
			return err
		}
		var kept []string
		changed, err := s.UpdateSetting(ctx, scope, protocol.SettingWorker, by,
			func(ctx context.Context, _ store.Tx, old json.RawMessage) (json.RawMessage, error) {
				// The lock of the change holds the defaults as they are.
				held, err := s.WorkerSettings(ctx, scope.User, scope.Worker)
				if err != nil {
					return nil, err
				}
				var defaults, own protocol.WorkerValues
				if err := workerValuesOf(held.Defaults, &defaults); err != nil {
					return nil, err
				}
				if err := workerValuesOf(old, &own); err != nil {
					return nil, err
				}
				next, keys, err := file.TakeOver(defaults, own)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", path, err)
				}
				kept = keys
				value, err := json.Marshal(next)
				if err == nil && old == nil && string(value) == "{}" {
					return nil, errNoWorkerSettings
				}
				return value, err
			})
		if err != nil && !errors.Is(err, errNoWorkerSettings) {
			return err
		}
		if len(kept) > 0 {
			fmt.Fprintf(stdout, "The store has a value for %s already, which stays.\n", strings.Join(kept, ", "))
		}
		if !changed {
			fmt.Fprintf(stdout, "Nothing changed: the store has every value of %s that belongs there.\n", path)
			return nil
		}
		fmt.Fprintf(stdout, "Took the values of %s over into the settings of %s:\n", path, owner)
		return showWorkerValues(ctx, s, scope, protocol.SettingWorker, owner, stdout)
	})
}

// workerValuesOf reads the stored settings into v; none leave it empty.
func workerValuesOf(stored json.RawMessage, v *protocol.WorkerValues) error {
	if stored == nil {
		return nil
	}
	return json.Unmarshal(stored, v)
}
