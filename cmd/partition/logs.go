package main

import (
	"errors"
	"flag"
	"io"
	"log/slog"
	"net/url"

	"github.com/GravionLabs/partition/internal/logs"
)

const logUsage = "[--logs-url <url> --logs-key-file <file> --logs-fingerprint <sha256:...>]"

// logFlags are the flags of the log viewer, the same for dispatch and worker.
type logFlags struct {
	url, keyFile, fingerprint *string
}

func addLogFlags(flags *flag.FlagSet) logFlags {
	return logFlags{
		url:         flags.String("logs-url", "", "the https URL of the ingestion of the log viewer"),
		keyFile:     flags.String("logs-key-file", "", "the file with the API key of the log viewer, mode 0600"),
		fingerprint: flags.String("logs-fingerprint", "", "the fingerprint of the certificate of the log viewer, sha256:<64 hex>"),
	}
}

// check refuses a part of the three flags.
func (f logFlags) check() error {
	set := 0
	for _, v := range []string{*f.url, *f.keyFile, *f.fingerprint} {
		if v != "" {
			set++
		}
	}
	if set != 0 && set != 3 {
		return errors.New("--logs-url, --logs-key-file and --logs-fingerprint go together")
	}
	return nil
}

// logger returns the logger of a command: the terminal, and with the flags
// also the viewer. The shipper is nil without them.
func (f logFlags) logger(stderr io.Writer, service string) (*slog.Logger, *logs.Shipper, error) {
	terminal := slog.NewTextHandler(stderr, nil)
	if *f.url == "" {
		return slog.New(terminal), nil, nil
	}
	key, err := logs.ReadKey(*f.keyFile)
	if err != nil {
		return nil, nil, err
	}
	shipper, err := logs.New(logs.Options{
		URL: *f.url, Key: key, Fingerprint: *f.fingerprint, Service: service, Terminal: terminal,
	})
	if err != nil {
		return nil, nil, err
	}
	return shipper.Logger(), shipper, nil
}

// databaseSecrets are the parts of the database URL no line may hold.
func databaseSecrets(database string) []string {
	out := []string{database}
	if u, err := url.Parse(database); err == nil && u.User != nil {
		if password, ok := u.User.Password(); ok {
			out = append(out, password)
		}
	}
	return out
}
