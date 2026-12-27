package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"go.yaml.in/yaml/v3"
)

const (
	settingsShowUsage   = "partition settings show"
	settingsLimitUsage  = "partition settings cost-limit (<usd> [--time-zone <zone>] | --clear) --by <user>"
	settingsTargetUsage = "partition settings targets [lead-p85|handover-rate|conflicts-per-item|release-success-rate (<value> | --clear) --by <user>]"
	settingsSchedUsage  = "partition settings schedule <user> <worker> [(<file> | --clear) --by <user>]"
	settingsWorkerUsage = "partition settings worker <user> <worker> [(<file> | --clear) --by <user>]"
	settingsDfltUsage   = "partition settings worker-defaults [(<file> | --clear) --by <user>]"
	configImportUsage   = "partition config import <file> --by <user>"
	noCostLimitToEndMsg = "Nothing changed: there is no limit."
)

var errNoCostLimit = errors.New("there is no limit")

var errNoSchedule = errors.New("there is no schedule")

// parseAnywhere parses flags that may follow the other arguments and returns
// those.
func parseAnywhere(flags *flag.FlagSet, args []string) ([]string, error) {
	var words []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			return words, nil
		}
		words = append(words, flags.Arg(0))
		args = flags.Args()[1:]
	}
}

// withStore runs do on the store of PARTITION_DATABASE_URL and returns the exit
// code.
func withStore(stderr io.Writer, do func(context.Context, *store.Store) error) int {
	fail := func(err error) int {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		return fail(fmt.Errorf("%s is not set", envDatabaseURL))
	}
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		return fail(err)
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err != nil {
		return fail(err)
	}
	if err := do(ctx, s); err != nil {
		return fail(err)
	}
	return 0
}

// settingsCommand runs partition settings, which shows and changes the settings
// of the store (ADR 0010). Who can write the database is an admin.
func settingsCommand(args []string, stdout, stderr io.Writer) int {
	usageError := func(usage string) int {
		fmt.Fprintln(stderr, "partition: usage: "+usage)
		return 2
	}
	switch {
	case len(args) == 1 && args[0] == "show":
		return withStore(stderr, func(ctx context.Context, s *store.Store) error { return showSettings(ctx, s, stdout) })
	case len(args) > 0 && args[0] == "flow":
		return flowSettingsCommand(args[1:], stdout, stderr)
	case len(args) > 0 && args[0] == "task":
		return taskSettingsCommand(args[1:], stdout, stderr)
	case len(args) > 0 && args[0] == "backup":
		return backupSettingsCommand(args[1:], stdout, stderr)
	case len(args) > 0 && args[0] == "schedule":
		return scheduleSettingCommand(args[1:], stdout, stderr)
	case len(args) > 0 && (args[0] == "worker" || args[0] == "worker-defaults"):
		return workerSettingsCommand(args[0] == "worker-defaults", args[1:], stdout, stderr)
	case len(args) > 0 && args[0] == "targets":
		return targetsCommand(args[1:], stdout, stderr)
	case len(args) > 0 && args[0] == "cost-limit":
	case len(args) > 0 && args[0] == "repo":
		return repoCommand(args[1:], stdout, stderr)
	case len(args) > 0 && args[0] == "labels":
		return labelsCommand(args[1:], stdout, stderr)
	default:
		return usageError(strings.Join([]string{settingsShowUsage, settingsLimitUsage, settingsTargetUsage, settingsSchedUsage, settingsWorkerUsage, settingsDfltUsage, settingsRepoUsage, settingsLabelsUsage, settingsFlowUsage, settingsTaskUsage, settingsBackupUsage}, "\n       "))
	}

	flags := flag.NewFlagSet("settings cost-limit", flag.ContinueOnError)
	flags.SetOutput(stderr)
	zone := flags.String("time-zone", "", "the IANA time zone of the day, default UTC")
	by := flags.String("by", "", "the user who makes the change (required)")
	clear := flags.Bool("clear", false, "remove the limit")
	words, err := parseAnywhere(flags, args[1:])
	if err != nil {
		return 2
	}
	zoneSet := false
	flags.Visit(func(f *flag.Flag) { zoneSet = zoneSet || f.Name == "time-zone" })
	if *by == "" || (*clear && (len(words) != 0 || zoneSet)) || (!*clear && len(words) != 1) {
		return usageError(settingsLimitUsage)
	}

	value := json.RawMessage("null")
	limit := &config.DailyCostLimit{TimeZone: *zone}
	var check store.SettingCheck
	if *clear {
		// A store without the setting stays without it: an import is still
		// possible then.
		check = func(_ context.Context, _ store.Tx, old json.RawMessage) error {
			if old == nil {
				return errNoCostLimit
			}
			return nil
		}
	} else {
		if limit.USD, err = strconv.ParseFloat(words[0], 64); err != nil {
			fmt.Fprintf(stderr, "partition: %q is not an amount\n", words[0])
			return 2
		}
		// The checks of config check.
		if err := limit.Check(); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 2
		}
		if value, err = store.CostLimitValue(limit.USD, limit.Location.String()); err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		changed, err := s.SetSetting(ctx, store.SettingScope{}, store.SettingCostLimit, value, *by, check)
		switch {
		case errors.Is(err, errNoCostLimit):
			fmt.Fprintln(stdout, noCostLimitToEndMsg)
		case err != nil:
			return err
		case !changed && *clear:
			fmt.Fprintln(stdout, noCostLimitToEndMsg)
		case !changed:
			fmt.Fprintln(stdout, "Nothing changed: the limit is that already.")
		case *clear:
			fmt.Fprintln(stdout, "Removed the cost limit of the day. It applies from the next claim on.")
		default:
			fmt.Fprintf(stdout, "Set the cost limit of the day to %s. It applies from the next claim on.\n",
				costLimitText(limit.USD, limit.Location))
		}
		return nil
	})
}

func costLimitText(usd float64, location *time.Location) string {
	return fmt.Sprintf("%s USD, time zone %s", strconv.FormatFloat(usd, 'f', -1, 64), location)
}

func showSettings(ctx context.Context, s *store.Store, stdout io.Writer) error {
	settings, err := s.ChangedSettings(ctx)
	if err != nil {
		return err
	}
	if len(settings) == 0 {
		fmt.Fprintln(stdout, "The store holds no setting.")
	}
	for _, set := range settings {
		name := set.Name
		// The limits of the flows are printed key by key below.
		if _, ok := protocol.FlowSettingPolicy(name); ok {
			continue
		}
		switch {
		case set.Scope.Repo != "":
			name = set.Scope.Repo + " " + name
		case set.Scope.Worker != "":
			name = set.Scope.User + "/" + set.Scope.Worker + " " + name
		}
		fmt.Fprintf(stdout, "%s: %s, changed by %s at %s\n",
			clean(name), clean(string(set.Value)), clean(set.By), set.At.Format(time.RFC3339))
	}
	for _, set := range settings {
		if policy, ok := protocol.FlowSettingPolicy(set.Name); ok {
			if err := showFlowLimits(ctx, s, policy, stdout); err != nil {
				return err
			}
		}
	}
	fmt.Fprintln(stdout, "A policy the store holds no limit for has the defaults:")
	printDefaults(stdout, "flows.<policy>")
	return nil
}

// scheduleSettingCommand runs partition settings schedule, which shows, sets
// and clears the schedule of the slots of one worker.
func scheduleSettingCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("settings schedule", flag.ContinueOnError)
	flags.SetOutput(stderr)
	by := flags.String("by", "", "the user who makes the change (required for one)")
	clear := flags.Bool("clear", false, "remove the schedule")
	words, err := parseAnywhere(flags, args)
	if err != nil {
		return 2
	}
	set := len(words) == 3
	change := set || *clear
	if len(words) < 2 || len(words) > 3 || (set && *clear) || change != (*by != "") {
		fmt.Fprintln(stderr, "partition: usage: "+settingsSchedUsage)
		return 2
	}
	user, worker := words[0], words[1]
	name := user + "/" + worker
	value := json.RawMessage("null")
	if set {
		entry, err := readSchedule(words[2], user, worker)
		if err == nil {
			value, err = store.ScheduleValue(*entry)
		}
		if err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		unknown := fmt.Errorf("there is no worker %q of user %q; add it with partition token create", worker, user)
		exists, err := s.WorkerExists(ctx, user, worker)
		if err != nil {
			return err
		}
		if !exists {
			return unknown
		}
		if !change {
			return showSchedule(ctx, s, user, worker, stdout)
		}
		var check store.SettingCheck
		if *clear {
			// As with the cost limit, a store without the setting stays without
			// it, so that an import is still possible.
			check = func(_ context.Context, _ store.Tx, old json.RawMessage) error {
				if old == nil {
					return errNoSchedule
				}
				return nil
			}
		}
		changed, err := s.SetSetting(ctx, store.SettingScope{User: user, Worker: worker}, store.SettingSchedule, value, *by, check)
		switch {
		case errors.Is(err, errNoSchedule):
			fmt.Fprintf(stdout, "Nothing changed: %s has no schedule.\n", name)
		case err != nil:
			return err
		case !changed && *clear:
			fmt.Fprintf(stdout, "Nothing changed: %s has no schedule.\n", name)
		case !changed:
			fmt.Fprintf(stdout, "Nothing changed: %s has that schedule already.\n", name)
		case *clear:
			fmt.Fprintf(stdout, "Removed the schedule of %s. It applies from the next claim on.\n", name)
		default:
			fmt.Fprintf(stdout, "Set the schedule of %s. It applies from the next claim on.\n", name)
		}
		return nil
	})
}

// readSchedule reads and checks a file with one entry as workers of
// partition.yaml had them; user and worker may be left out, and name the worker
// of the command when they are there.
func readSchedule(path, user, worker string) (*config.WorkerSchedule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entry config.Worker
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&entry); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: more than one YAML document", path)
	}
	if (entry.User != "" && entry.User != user) || (entry.Worker != "" && entry.Worker != worker) {
		return nil, fmt.Errorf("%s: names another worker than %s/%s", path, user, worker)
	}
	if err := entry.WorkerSchedule.Check(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &entry.WorkerSchedule, nil
}

// showSchedule prints the schedule in the form a file of it has.
func showSchedule(ctx context.Context, s *store.Store, user, worker string, stdout io.Writer) error {
	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	for _, set := range settings {
		if set.Scope != (store.SettingScope{User: user, Worker: worker}) || set.Name != store.SettingSchedule {
			continue
		}
		entry, err := store.ParseSchedule(set.Value)
		if err != nil {
			return err
		}
		if entry == nil {
			break
		}
		data, err := yaml.Marshal(entry)
		if err != nil {
			return err
		}
		_, err = stdout.Write(data)
		return err
	}
	fmt.Fprintf(stdout, "%s/%s has no schedule.\n", user, worker)
	return nil
}

// configImport runs partition config import, which takes the settings that moved
// into the store over from a partition.yaml (ADR 0010). It does not change the
// file.
func configImport(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("config import", flag.ContinueOnError)
	flags.SetOutput(stderr)
	by := flags.String("by", "", "the user who makes the change (required)")
	words, err := parseAnywhere(flags, args)
	if err != nil {
		return 2
	}
	if len(words) != 1 || *by == "" {
		fmt.Fprintln(stderr, "partition: usage: "+configImportUsage)
		return 2
	}
	path := words[0]
	fail := func(err error) int {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	file, err := config.LoadMoved(path, flow.Builtin())
	if err != nil {
		return fail(err)
	}
	keys := strings.Join(file.MovedKeys(), ", ")
	moved, values, err := movedSettings(file)
	if err != nil {
		return fail(err)
	}
	if len(moved) == 0 {
		fmt.Fprintf(stdout, "%s has no setting to import.\n", path)
		if keys != "" {
			fmt.Fprintf(stdout, "Delete these keys from it: %s\n", keys)
		}
		return 0
	}
	for _, r := range file.Repos {
		if r.CodeScanning != nil {
			if err := scanningRefusalOf(context.Background(), file, r.Repo, dispatcher.CodeScanningRefusal); err != nil {
				return fail(err)
			}
		}
		if r.SecretScanning {
			if err := scanningRefusalOf(context.Background(), file, r.Repo, dispatcher.SecretScanningRefusal); err != nil {
				return fail(err)
			}
		}
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		// The check of the workers that the start of the dispatcher made.
		if err := file.CheckWorkers(ctx, s.WorkerExists); err != nil {
			return err
		}
		err := dispatcher.ImportRepositories(ctx, s, moved, *by)
		var held *store.HeldError
		if errors.As(err, &held) {
			return fmt.Errorf("nothing is imported: the store holds %s already, see `%s`; delete these keys from %s: %s",
				strings.Join(held.Names, ", "), settingsShowUsage, path, keys)
		}
		if err != nil {
			return err
		}
		for _, v := range values {
			fmt.Fprintf(stdout, "Imported %s\n", v)
		}
		fmt.Fprintf(stdout, "%s is unchanged. Delete these keys from it: %s\n"+
			"Then run partition restart --pid-file <file> of the dispatcher.\n", path, keys)
		return nil
	})
}

// movedSettings are the settings a file holds for the store, each with what the
// import says of it.
func movedSettings(file *config.File) (moved []store.Setting, values []string, err error) {
	if l := file.DailyCostLimit; l != nil {
		value, err := store.CostLimitValue(l.USD, l.Location.String())
		if err != nil {
			return nil, nil, err
		}
		moved = append(moved, store.Setting{Name: store.SettingCostLimit, Value: value})
		values = append(values, store.SettingCostLimit+": "+costLimitText(l.USD, l.Location))
	}
	for _, w := range file.Workers {
		value, err := store.ScheduleValue(w.WorkerSchedule)
		if err != nil {
			return nil, nil, err
		}
		moved = append(moved, store.Setting{
			Scope: store.SettingScope{User: w.User, Worker: w.Worker}, Name: store.SettingSchedule, Value: value,
		})
		values = append(values, store.SettingSchedule+" of "+w.User+"/"+w.Worker)
	}
	if g := file.GitHub; g != nil {
		for _, l := range []struct {
			name  string
			value any
			set   bool
		}{
			{dispatcher.SettingAcceptLabel, g.AcceptLabel, g.AcceptLabel != nil},
			{dispatcher.SettingSkipLabels, g.SkipLabels, g.SkipLabels != nil},
		} {
			if !l.set {
				continue
			}
			value, err := json.Marshal(l.value)
			if err != nil {
				return nil, nil, err
			}
			moved = append(moved, store.Setting{Name: l.name, Value: value})
			values = append(values, l.name+": "+string(value))
		}
	}
	if err := addInstanceLimits(file, &moved, &values); err != nil {
		return nil, nil, err
	}
	limits := file.FlowLimits()
	for _, policy := range slices.Sorted(maps.Keys(limits)) {
		value, err := json.Marshal(limits[policy])
		if err != nil {
			return nil, nil, err
		}
		moved = append(moved, store.Setting{Name: protocol.FlowSetting(policy), Value: value})
		values = append(values, "flows."+policy+": "+string(value))
	}
	for _, r := range file.Repos {
		set, err := dispatcher.RepositorySetting(r)
		if err != nil {
			return nil, nil, err
		}
		moved = append(moved, set)
		values = append(values, "repository "+r.Repo+", switched on")
	}
	return moved, values, nil
}
