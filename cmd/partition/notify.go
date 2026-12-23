package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/notify"
)

// notifyTransport is the transport of the messages; nil is the default one.
// Tests trust their own server with it.
var notifyTransport http.RoundTripper

// loadNotify returns the client of notify.url_file and the address it holds;
// without a notify section both are empty.
func loadNotify(settings *config.File) (*notify.Client, string, error) {
	if settings.Notify == nil {
		return nil, "", nil
	}
	address, err := config.ReadNotifyURL(settings.Notify.URLFile)
	if err != nil {
		return nil, "", fmt.Errorf("notify.url_file: %w", err)
	}
	client, err := notify.New(address, notifyTransport)
	if err != nil {
		return nil, "", fmt.Errorf("notify.url_file: %w", err)
	}
	return client, address, nil
}

// notifyCommand runs partition notify test: one message, without the database.
func notifyCommand(args []string, stdout, stderr io.Writer) int {
	const usageLine = "partition: usage: partition notify test --config <file>"
	if len(args) == 0 || args[0] != "test" {
		fmt.Fprintln(stderr, usageLine)
		return 2
	}
	flags := flag.NewFlagSet("notify test", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "partition.yaml (required)")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *configPath == "" {
		fmt.Fprintln(stderr, usageLine)
		return 2
	}
	settings, err := config.Load(*configPath, flow.Builtin())
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	client, _, err := loadNotify(settings)
	if err == nil && client == nil {
		err = fmt.Errorf("notify: the section is missing, nothing is sent")
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: config %s: %v\n", *configPath, err)
		return 1
	}
	if err := client.Send(context.Background(), notify.Test()); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "Sent one message.")
	return 0
}
