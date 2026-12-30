package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"go.yaml.in/yaml/v4"
)

var errNoWorkerSettings = errors.New("there are no settings")

// workerSettingsCommand runs partition settings worker and worker-defaults,
// which show, set and clear the settings of one worker or of all.
func workerSettingsCommand(defaults bool, args []string, stdout, stderr io.Writer) int {
	usage, names := settingsWorkerUsage, 2
	if defaults {
		usage, names = settingsDfltUsage, 0
	}
	flags := flag.NewFlagSet("settings worker", flag.ContinueOnError)
	flags.SetOutput(stderr)
	by := flags.String("by", "", "the user who makes the change (required for one)")
	clear := flags.Bool("clear", false, "remove the settings")
	from := new(string)
	if !defaults {
		from = flags.String("from", "", "take the values of this worker.yaml over that the store does not have")
	}
	words, err := parseAnywhere(flags, args)
	if err != nil {
		return 2
	}
	set := len(words) == names+1
	changes := 0
	for _, one := range []bool{set, *clear, *from != ""} {
		if one {
			changes++
		}
	}
	change := changes > 0
	if len(words) < names || len(words) > names+1 || changes > 1 || change != (*by != "") {
		fmt.Fprintln(stderr, "partition: usage: "+usage)
		return 2
	}
	name, scope, owner := protocol.SettingWorkerDefaults, store.SettingScope{}, "the workers"
	if !defaults {
		name, scope = protocol.SettingWorker, store.SettingScope{User: words[0], Worker: words[1]}
		owner = words[0] + "/" + words[1]
	}
	if *from != "" {
		return takeOverWorkerFile(scope, *from, *by, stdout, stderr)
	}
	value := json.RawMessage("null")
	if set {
		values, err := readWorkerValues(words[names])
		if err == nil {
			value, err = json.Marshal(values)
		}
		if err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		if !defaults {
			if err := knownWorker(ctx, s, scope); err != nil {
				return err
			}
		}
		if !change {
			return showWorkerValues(ctx, s, scope, name, owner, stdout)
		}
		var check store.SettingCheck
		if *clear {
			check = func(_ context.Context, _ store.Tx, old json.RawMessage) error {
				if old == nil {
					return errNoWorkerSettings
				}
				return nil
			}
		}
		changed, err := s.SetSetting(ctx, scope, name, value, *by, check)
		switch {
		case errors.Is(err, errNoWorkerSettings), err == nil && !changed && *clear:
			fmt.Fprintf(stdout, "Nothing changed: the store holds no settings of %s.\n", owner)
		case err != nil:
			return err
		case !changed:
			fmt.Fprintf(stdout, "Nothing changed: the store holds those settings of %s already.\n", owner)
		case *clear:
			fmt.Fprintf(stdout, "Removed the settings of %s. The dispatcher sends this from the next exchange on.\n", owner)
		default:
			fmt.Fprintf(stdout, "Set the settings of %s. The dispatcher sends them from the next exchange on.\n", owner)
		}
		return nil
	})
}

// knownWorker is an error for a worker that does not exist.
func knownWorker(ctx context.Context, s *store.Store, scope store.SettingScope) error {
	exists, err := s.WorkerExists(ctx, scope.User, scope.Worker)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("there is no worker %q of user %q; add it with partition token create", scope.Worker, scope.User)
	}
	return nil
}

// readWorkerValues reads and checks a file with settings of workers.
func readWorkerValues(path string) (protocol.WorkerValues, error) {
	var values protocol.WorkerValues
	data, err := os.ReadFile(path)
	if err != nil {
		return values, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&values); err != nil && !errors.Is(err, io.EOF) {
		return values, fmt.Errorf("%s: %w", path, err)
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return values, fmt.Errorf("%s: more than one YAML document", path)
	}
	if err := config.CheckWorkerValues(values); err != nil {
		return values, fmt.Errorf("%s: %w", path, err)
	}
	return values, nil
}

// showWorkerValues prints the settings in the form a file of them has.
func showWorkerValues(ctx context.Context, s *store.Store, scope store.SettingScope, name, owner string, stdout io.Writer) error {
	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	for _, set := range settings {
		if set.Scope != scope || set.Name != name || string(set.Value) == "null" {
			continue
		}
		var values protocol.WorkerValues
		if err := json.Unmarshal(set.Value, &values); err != nil {
			return err
		}
		data, err := yaml.Marshal(values)
		if err != nil {
			return err
		}
		_, err = stdout.Write(data)
		return err
	}
	fmt.Fprintf(stdout, "The store holds no settings of %s.\n", owner)
	return nil
}
