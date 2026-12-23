package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	settingsShowUsage   = "partition settings show"
	settingsLimitUsage  = "partition settings cost-limit (<usd> [--time-zone <zone>] | --clear) --by <user>"
	configImportUsage   = "partition config import <file> --by <user>"
	noCostLimitToEndMsg = "Nothing changed: there is no limit."
)

var errNoCostLimit = errors.New("there is no limit")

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
	case len(args) > 0 && args[0] == "cost-limit":
	case len(args) > 0 && args[0] == "repo":
		return repoCommand(args[1:], stdout, stderr)
	case len(args) > 0 && args[0] == "labels":
		return labelsCommand(args[1:], stdout, stderr)
	default:
		return usageError(strings.Join([]string{settingsShowUsage, settingsLimitUsage, settingsRepoUsage, settingsLabelsUsage}, "\n       "))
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
		switch {
		case set.Scope.Repo != "":
			name = set.Scope.Repo + " " + name
		case set.Scope.Worker != "":
			name = set.Scope.User + "/" + set.Scope.Worker + " " + name
		}
		fmt.Fprintf(stdout, "%s: %s, changed by %s at %s\n",
			clean(name), clean(string(set.Value)), clean(set.By), set.At.Format(time.RFC3339))
	}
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
	var moved []store.Setting
	var values []string
	if l := file.DailyCostLimit; l != nil {
		value, err := store.CostLimitValue(l.USD, l.Location.String())
		if err != nil {
			return fail(err)
		}
		moved = append(moved, store.Setting{Name: store.SettingCostLimit, Value: value})
		values = append(values, store.SettingCostLimit+": "+costLimitText(l.USD, l.Location))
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
				return fail(err)
			}
			moved = append(moved, store.Setting{Name: l.name, Value: value})
			values = append(values, l.name+": "+string(value))
		}
	}
	for _, r := range file.Repos {
		set, err := dispatcher.RepositorySetting(r)
		if err != nil {
			return fail(err)
		}
		moved = append(moved, set)
		values = append(values, "repository "+r.Repo+", switched on")
	}
	if len(moved) == 0 {
		fmt.Fprintf(stdout, "%s has no setting to import.\n", path)
		if keys != "" {
			fmt.Fprintf(stdout, "Delete these keys from it: %s\n", keys)
		}
		return 0
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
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
