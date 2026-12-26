// partition settings targets: the targets of four figures of the report.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

// targetFigure is one figure of partition settings targets.
type targetFigure struct {
	word, setting string
	// parse reads a value as a person writes it, show writes one.
	parse func(string) (float64, error)
	show  func(float64) string
}

var targetFigures = []targetFigure{
	{"lead-p85", store.SettingTargetLead,
		func(text string) (float64, error) {
			d, err := time.ParseDuration(text)
			if err != nil {
				return 0, fmt.Errorf("%q is not a time such as 36h or 90m", text)
			}
			return d.Seconds(), nil
		},
		func(v float64) string { return "at most " + time.Duration(v*float64(time.Second)).String() }},
	{"handover-rate", store.SettingTargetHandoverRate, parseShare,
		func(v float64) string { return "at most " + showShare(v) }},
	{"conflicts-per-item", store.SettingTargetConflicts,
		func(text string) (float64, error) {
			v, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return 0, fmt.Errorf("%q is not a number", text)
			}
			return v, nil
		},
		func(v float64) string { return "at most " + strconv.FormatFloat(v, 'f', -1, 64) }},
	{"release-success-rate", store.SettingTargetReleaseSuccess, parseShare,
		func(v float64) string { return "at least " + showShare(v) }},
}

// parseShare reads a share as 25% or 0.25.
func parseShare(text string) (float64, error) {
	number, percent := strings.CutSuffix(text, "%")
	v, err := strconv.ParseFloat(number, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a share such as 25%% or 0.25", text)
	}
	if percent {
		v /= 100
	}
	return v, nil
}

func showShare(v float64) string {
	// 12 digits drop what multiplying by 100 adds.
	return strconv.FormatFloat(v*100, 'g', 12, 64) + "%"
}

var errNoTarget = errors.New("there is no target")

// targetsCommand runs partition settings targets, which shows, sets and clears
// the targets.
func targetsCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("settings targets", flag.ContinueOnError)
	flags.SetOutput(stderr)
	by := flags.String("by", "", "the user who makes the change (required for one)")
	clear := flags.Bool("clear", false, "remove the target")
	words, err := parseAnywhere(flags, args)
	if err != nil {
		return 2
	}
	usageError := func() int {
		fmt.Fprintln(stderr, "partition: usage: "+settingsTargetUsage)
		return 2
	}
	if len(words) == 0 {
		if *clear || *by != "" {
			return usageError()
		}
		return withStore(stderr, func(ctx context.Context, s *store.Store) error { return showTargets(ctx, s, stdout) })
	}
	at := slices.IndexFunc(targetFigures, func(f targetFigure) bool { return f.word == words[0] })
	if at < 0 || *by == "" || (*clear && len(words) != 1) || (!*clear && len(words) != 2) {
		return usageError()
	}
	figure := targetFigures[at]
	value := json.RawMessage("null")
	var target float64
	var check store.SettingCheck
	if *clear {
		// As with the cost limit, a store without the setting stays without it.
		check = func(_ context.Context, _ store.Tx, old json.RawMessage) error {
			if old == nil || string(old) == "null" {
				return errNoTarget
			}
			return nil
		}
	} else {
		target, err = figure.parse(words[1])
		if err == nil {
			err = store.CheckTarget(figure.setting, target)
		}
		if err == nil {
			value, err = json.Marshal(target)
		}
		if err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 2
		}
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		changed, err := s.SetSetting(ctx, store.SettingScope{}, figure.setting, value, *by, check)
		switch {
		case errors.Is(err, errNoTarget):
			fmt.Fprintf(stdout, "Nothing changed: %s has no target.\n", figure.word)
		case err != nil:
			return err
		case !changed:
			fmt.Fprintf(stdout, "Nothing changed: the target of %s is that already.\n", figure.word)
		case *clear:
			fmt.Fprintf(stdout, "Removed the target of %s.\n", figure.word)
		default:
			fmt.Fprintf(stdout, "Set the target of %s: %s.\n", figure.word, figure.show(target))
		}
		return nil
	})
}

// showTargets prints the target of each of the four figures with who changed it
// and when.
func showTargets(ctx context.Context, s *store.Store, stdout io.Writer) error {
	settings, err := s.ChangedSettings(ctx)
	if err != nil {
		return err
	}
	for _, figure := range targetFigures {
		line := "no target"
		for _, set := range settings {
			if set.Name != figure.setting || set.Scope != (store.SettingScope{}) {
				continue
			}
			var value *float64
			if err := json.Unmarshal(set.Value, &value); err != nil {
				return fmt.Errorf("%s: %w", set.Name, err)
			}
			if value != nil {
				line = figure.show(*value)
			}
			line += fmt.Sprintf(", changed by %s at %s", clean(set.By), set.At.Format(time.RFC3339))
		}
		fmt.Fprintf(stdout, "%s: %s\n", figure.word, line)
	}
	return nil
}
