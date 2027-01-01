package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

// replayReportFlags are the flags the comparison of two replays takes; every
// other flag of partition report is of a period.
var replayReportFlags = []string{"replay", "compare-replay", "by", "format"}

// replayReport runs partition report --replay, which prints two ended runs of a
// replay set beside each other.
func replayReport(flags *flag.FlagSet, stdout, stderr io.Writer) int {
	value := func(name string) string { return flags.Lookup(name).Value.String() }
	var other []string
	flags.Visit(func(f *flag.Flag) {
		if !slices.Contains(replayReportFlags, f.Name) {
			other = append(other, "--"+f.Name)
		}
	})
	if len(other) > 0 {
		fmt.Fprintf(stderr, "partition: --replay does not go with %s\n", other[0])
		return 2
	}
	name, compared, by, format := value("replay"), value("compare-replay"), value("by"), value("format")
	if err := checkBy(by, true); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		fmt.Fprintln(stderr, "partition: usage: "+replayReportUsage)
		return 2
	}
	if flags.NArg() != 0 || name == "" || compared == "" || (format != "markdown" && format != "json") {
		fmt.Fprintln(stderr, "partition: usage: "+replayReportUsage)
		return 2
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		c, err := report.CompareReplays(ctx, s, name, compared, by, time.Now())
		if err != nil {
			return err
		}
		return writeReport(stdout, c, format)
	})
}
