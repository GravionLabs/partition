package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/store"
)

// configCommand runs partition config check: the checks of dispatch without
// starting it.
func configCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 && args[1] == "import" {
		return configImport(args[2:], stdout, stderr)
	}
	if len(args) != 3 || args[1] != "check" {
		fmt.Fprintln(stderr, "partition: usage: partition config check <file>\n       "+configImportUsage)
		return 2
	}
	path := args[2]
	settings, _, err := loadSettings(path, slog.New(slog.DiscardHandler))
	if err == nil {
		if _, _, notifyErr := loadNotify(settings); notifyErr != nil {
			err = fmt.Errorf("config %s: %w", path, notifyErr)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	for _, warning := range settings.PromptKeys() {
		fmt.Fprintf(stderr, "partition: warning: config %s: %s\n", path, warning)
	}
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		fmt.Fprintf(stdout, "Skipped the checks of repositories and users: %s is not set.\n", envDatabaseURL)
		fmt.Fprintf(stdout, "%s passes the other checks.\n", path)
		return 0
	}
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	var current *config.File
	if err == nil {
		var held []store.Setting
		var stored config.Stored
		if held, err = s.Settings(ctx); err == nil {
			if stored, err = dispatcher.DecodeRepositories(held); err == nil {
				current, err = settings.WithStored(stored)
			}
		}
	}
	if err == nil {
		err = current.CheckUsers(ctx, s.UserExists)
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	for _, warning := range current.UnknownNames() {
		fmt.Fprintf(stderr, "partition: warning: config %s: %s\n", path, warning)
	}
	printStarts(stdout, current)
	fmt.Fprintf(stdout, "%s passes all checks.\n", path)
	return 0
}

// printStarts names, per repository and route, the flow and version new items
// start on. A version the file sets is pointed out, so that it is not
// forgotten.
func printStarts(w io.Writer, settings *config.File) {
	for _, s := range settings.Starts() {
		of := s.Repo
		if s.Label != "" {
			of += ", label " + s.Label
		}
		pinned := ""
		if s.Pinned {
			pinned = fmt.Sprintf(", version set there; the latest is v%d", s.Latest)
		}
		fmt.Fprintf(w, "New items of %s: flow %s v%d (flows.%s%s).\n", of, s.Flow, s.Version, s.Policy, pinned)
	}
}
