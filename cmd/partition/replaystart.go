package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/store"
)

const replayStartUsage = "partition replay start <set> --config <file> --name <run> --cost-limit <usd> --by <user>"

// runName is a name of a replay run, which is part of the names of its
// branches.
var runName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

const maxRunName = 40

// replayStart runs partition replay start: it records a run of a replay set,
// which the dispatcher then delivers (docs/replay.md). It writes nothing to
// GitHub itself.
func replayStart(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("replay start", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "partition.yaml with the flows, models and prompts of the run")
	name := flags.String("name", "", "name of the run")
	limit := flags.String("cost-limit", "", "cost in USD at which the run starts no further session, at most 10")
	by := flags.String("by", "", "who starts the run and releases the texts of the set with it")
	words, err := parseAnywhere(flags, args)
	if err != nil {
		return 2
	}
	if len(words) != 1 || *configPath == "" || *name == "" || *limit == "" || *by == "" {
		fmt.Fprintln(stderr, "partition: usage: "+replayStartUsage)
		return 2
	}
	usd, err := strconv.ParseFloat(*limit, 64)
	// Written so that NaN is refused.
	if err != nil || !(usd > 0 && usd <= store.MaxReplayLimitUSD) {
		fmt.Fprintf(stderr, "partition: --cost-limit is above 0 and at most %d USD\n", store.MaxReplayLimitUSD)
		return 2
	}
	if len(*name) > maxRunName || !runName.MatchString(*name) {
		fmt.Fprintf(stderr, "partition: --name has at most %d lower-case letters, digits and single hyphens between them\n", maxRunName)
		return 2
	}
	set, err := config.LoadReplaySet(words[0])
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	var faults []string
	if failed := withStore(stderr, func(ctx context.Context, s *store.Store) error {
		run := store.ReplayRun{Name: *name, Set: set.Name, LimitUSD: usd, StartedBy: *by}
		faults, err = startReplay(ctx, s, *configPath, set, run)
		return err
	}); failed != 0 {
		return failed
	}
	if len(faults) != 0 {
		printFaults(stderr, set.Name, faults)
		return 1
	}
	fmt.Fprintf(stdout, "The replay run %s of the set %s is started: %d issues of %s, at most %g USD. The dispatcher delivers it.\n",
		*name, clean(set.Name), len(set.Issues), clean(set.Repository), usd)
	return 0
}

// startReplay refuses what a replay check refuses and records the run; the
// faults are those of the set.
func startReplay(ctx context.Context, s *store.Store, configPath string, set *config.ReplaySet, run store.ReplayRun) ([]string, error) {
	repo, err := sandboxRepository(ctx, s, set.Repository)
	if err != nil {
		return nil, err
	}
	run.Repo = repo
	if err := s.ReplayCheck(ctx, run.Name); err != nil {
		return nil, err
	}
	file, err := replayConfig(ctx, s, configPath)
	if err != nil {
		return nil, err
	}
	// The run would wait for ever: nothing new is accepted there.
	if !file.Accepting(repo) {
		return nil, fmt.Errorf("the repository %s is switched off; partition settings repo on %s --by <user> switches it on", repo, repo)
	}
	gh, err := replayApp(configPath)
	if err != nil {
		return nil, err
	}
	faults, err := checkReplaySet(ctx, gh, repo, set.Issues)
	if err != nil || len(faults) != 0 {
		return faults, err
	}
	items, err := replayItems(ctx, gh.parts.replays, file, run, set.Issues)
	if err != nil {
		return nil, err
	}
	if run.ConfigSHA256, err = replayConfigHash(configPath, items); err != nil {
		return nil, err
	}
	return nil, s.StartReplay(ctx, run, items)
}

// replayConfig is the file at path with the repositories, labels and limits of
// the store, as the dispatcher reads them.
func replayConfig(ctx context.Context, s *store.Store, path string) (*config.File, error) {
	file, err := config.Load(path, flow.Builtin())
	if err != nil {
		return nil, err
	}
	held, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := dispatcher.DecodeRepositories(held)
	if err != nil {
		return nil, err
	}
	return file.WithStored(stored)
}

// replayItems reads the issues of the set and gives each the flow and policy of
// its route in the file, with the branch of the item as base. A run merges
// directly: a merge train builds on a base that runs CI for it.
func replayItems(ctx context.Context, replays *github.Replays, file *config.File, run store.ReplayRun, issues []config.ReplayIssue) ([]store.ReplayItem, error) {
	items := make([]store.ReplayItem, 0, len(issues))
	for n, issue := range issues {
		title, body, labels, err := replays.ReplayText(ctx, run.Repo, issue.Number)
		if err != nil {
			return nil, err
		}
		name, version, policy, err := file.Route(run.Repo, labels)
		if err != nil {
			return nil, err
		}
		if version == 0 {
			latest, ok := flow.Builtin().Latest(name)
			if !ok {
				return nil, errors.New("no flow " + name)
			}
			version = latest.Version()
		}
		item := store.ReplayItem{
			Run: run.Name, N: n + 1, Source: issue.Number, Commit: issue.Commit,
			Title: title, Body: body, FlowName: name, FlowVersion: version,
		}
		policy.Base = item.Branch()
		policy.Merge, policy.TrainSize, policy.TrainWaitMinutes = "", 0, 0
		if item.Policy, err = json.Marshal(policy); err != nil {
			return nil, err
		}
		if err := flow.Validate(flow.SchemaPolicy, item.Policy); err != nil {
			return nil, fmt.Errorf("policy: %w", err)
		}
		items = append(items, item)
	}
	return items, nil
}

// replayConfigHash is the SHA-256 of the file and of the prompts the policies of
// the items took from it.
func replayConfigHash(path string, items []store.ReplayItem) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	hash.Write(data)
	prompts := map[string]bool{}
	for _, item := range items {
		var policy flow.Policy
		if err := json.Unmarshal(item.Policy, &policy); err != nil {
			return "", err
		}
		for role, text := range policy.Prompts {
			prompts[role+"\x00"+text] = true
		}
	}
	for _, prompt := range slices.Sorted(maps.Keys(prompts)) {
		fmt.Fprintf(hash, "\x00%s", prompt)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
