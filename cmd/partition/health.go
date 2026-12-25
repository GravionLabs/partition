package main

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/pinned"
	"github.com/GravionLabs/partition/internal/protocol"
)

const healthUsage = "partition health --dispatcher <url> (--fingerprint <sha256:...> | --cert <file>) [--timeout <d>]"

const (
	healthTimeout  = 10 * time.Second
	maxHealthBytes = 64 << 10
)

// healthCommand asks the dispatcher for its health and ends with 0 when every
// part works, else with 1, so that a container without a shell can check
// itself. It takes no token.
func healthCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("health", flag.ContinueOnError)
	flags.SetOutput(stderr)
	url := flags.String("dispatcher", "", "the https URL of a listener of the dispatcher (required)")
	fingerprint := flags.String("fingerprint", "", "the pinned certificate, sha256:<64 hex>")
	certPath := flags.String("cert", "", "or the file with that certificate in PEM")
	timeout := flags.Duration("timeout", healthTimeout, "how long to wait for the answer")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	switch {
	case flags.NArg() != 0 || *url == "" || (*fingerprint == "") == (*certPath == ""):
		fmt.Fprintln(stderr, "partition: usage: "+healthUsage)
		return 2
	case *fingerprint != "" && !fingerprintForm.MatchString(*fingerprint):
		fmt.Fprintln(stderr, "partition: --fingerprint must be sha256: and 64 lowercase hex digits")
		return 2
	case *timeout <= 0:
		fmt.Fprintf(stderr, "partition: --timeout %s is not positive\n", *timeout)
		return 2
	}
	if err := askHealth(context.Background(), *url, *fingerprint, *certPath, *timeout); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "ok")
	return 0
}

// askHealth returns nil for the status 200, else what is wrong.
func askHealth(ctx context.Context, url, fingerprint, certPath string, timeout time.Duration) error {
	if certPath != "" {
		var err error
		if fingerprint, err = fingerprintOfFile(certPath); err != nil {
			return err
		}
	}
	base, client, err := pinned.Client(url, fingerprint, timeout)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+protocol.PathHealth, nil)
	if err != nil {
		return errors.New("the dispatcher URL is not valid")
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach the dispatcher: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK {
		return nil
	}
	var parts []protocol.HealthPart
	var failing []string
	if json.NewDecoder(io.LimitReader(res.Body, maxHealthBytes)).Decode(&parts) == nil {
		for _, p := range parts {
			if p.State != protocol.PartOK {
				failing = append(failing, clean(p.Name))
			}
		}
	}
	if len(failing) == 0 {
		return fmt.Errorf("the dispatcher answered %d", res.StatusCode)
	}
	return fmt.Errorf("failing: %s", strings.Join(failing, ", "))
}

// fingerprintOfFile is the fingerprint of the first certificate of a PEM file,
// the one a listener presents.
func fingerprintOfFile(path string) (string, error) {
	rest, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("certificate: %w", err)
	}
	for {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			return "", fmt.Errorf("certificate: %s holds none in PEM", path)
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return "", fmt.Errorf("certificate: %w", err)
		}
		return dispatcher.Fingerprint(block.Bytes), nil
	}
}
