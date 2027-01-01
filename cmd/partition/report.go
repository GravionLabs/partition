package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

const reportUsage = "partition report --since <time> [--until <time>] [--compare <time> [--compare-until <time>]] [--repo <owner/repo>] [--findings] [--by flow|model|<setting>] [--format markdown|json]"

const replayReportUsage = "partition report --replay <run> --compare-replay <run> [--by flow|model] [--format markdown|json]"

// parseTime reads an RFC 3339 time, or a day or minute in UTC.
func parseTime(text string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04", time.DateOnly} {
		if t, err := time.Parse(layout, text); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a time, want 2026-12-22, 2026-12-22T08:00 (both UTC) or 2026-12-22T08:00:00+01:00", text)
}

// reportOfPeriods is the report of one period or a comparison of two.
type reportOfPeriods interface {
	Markdown(io.Writer) error
	ListFindings()
	GroupBy(string)
	ReadComplexity(context.Context, *store.Store) error
}

// checkBy refuses a --by that is no group, and a setting beside a comparison:
// one period already has the values of a setting beside each other.
func checkBy(by string, compared bool) error {
	switch {
	case by == "" || by == report.ByFlow || by == report.ByModel:
		return nil
	case !report.IsSetting(by):
		return fmt.Errorf("--by: there is no %q; it takes %s, %s or a setting: %s",
			by, report.ByFlow, report.ByModel, strings.Join(report.Settings(), ", "))
	case compared:
		return fmt.Errorf("--by %s does not go with a comparison: one period already has the values beside each other", by)
	}
	return nil
}

// writeReport writes the report as markdown or json.
func writeReport(w io.Writer, r interface{ Markdown(io.Writer) error }, format string) error {
	if format != "json" {
		return r.Markdown(w)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

// reportCommand prints the figures of a period from the store, or those of two
// periods or two replay runs beside each other.
func reportCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("report", flag.ContinueOnError)
	flags.SetOutput(stderr)
	sinceText := flags.String("since", "", "the start of the period (required)")
	untilText := flags.String("until", "", "the end of the period, excluded (default now)")
	compareText := flags.String("compare", "", "the start of a second period to compare with, of the same length")
	compareUntilText := flags.String("compare-until", "", "the end of the second period, excluded")
	findings := flags.Bool("findings", false, "also list every finding of the reviews")
	by := flags.String("by", "", "also group the figures: flow, model or a setting, as partition settings names it")
	repo := flags.String("repo", "", "only the items of this owner/repo")
	format := flags.String("format", "markdown", "markdown or json")
	replay := flags.String("replay", "", "a replay run to compare with that of --compare-replay")
	compareReplay := flags.String("compare-replay", "", "the replay run to compare with that of --replay")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *replay != "" || *compareReplay != "" {
		return replayReport(flags, stdout, stderr)
	}
	if flags.NArg() != 0 || *sinceText == "" || (*format != "markdown" && *format != "json") ||
		(*compareUntilText != "" && *compareText == "") {
		fmt.Fprintln(stderr, "partition: usage: "+reportUsage)
		fmt.Fprintln(stderr, "partition: usage: "+replayReportUsage)
		return 2
	}
	if err := checkBy(*by, *compareText != ""); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		fmt.Fprintln(stderr, "partition: usage: "+reportUsage)
		fmt.Fprintln(stderr, "partition: usage: "+replayReportUsage)
		return 2
	}
	until := time.Now()
	since, err := parseTime(*sinceText)
	if err == nil && *untilText != "" {
		until, err = parseTime(*untilText)
	}
	var compare, compareUntil time.Time
	if err == nil && *compareText != "" {
		compare, err = parseTime(*compareText)
		compareUntil = compare.Add(until.Sub(since))
		if err == nil && *compareUntilText != "" {
			compareUntil, err = parseTime(*compareUntilText)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 2
	}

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
	var r reportOfPeriods
	targets, err := s.Targets(ctx)
	if err != nil {
		return fail(err)
	}
	if *compareText != "" {
		var c report.Comparison
		c, err = report.Compare(ctx, s, since, until, compare, compareUntil, *repo)
		c.Judge(targets)
		r = &c
	} else {
		var one report.Report
		one, err = report.Read(ctx, s, since, until, *repo)
		one.Targets = report.Judge(one, targets)
		r = &one
	}
	if err == nil {
		err = r.ReadComplexity(ctx, s)
	}
	if err == nil && *findings {
		r.ListFindings()
	}
	if err != nil {
		return fail(err)
	}
	if *by != "" {
		r.GroupBy(*by)
	}
	if err = writeReport(stdout, r, *format); err != nil {
		return fail(err)
	}
	return 0
}
