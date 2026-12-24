package main

import (
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/GravionLabs/partition/internal/dispatcher"
)

const (
	certInitUsage   = "partition cert init --host <name> [--cert <file>] [--key <file>] [--keep]"
	certCAUsage     = "partition cert ca --host <name> [--ca-cert <file>] [--ca-key <file>]"
	certServerUsage = "partition cert server [--ca-cert <file>] [--ca-key <file>] [--cert <file>] [--key <file>]"
)

// certCommand runs partition cert init, ca and server. Each prints the
// fingerprint of the certificate it made on stdout.
func certCommand(args []string, stdout, stderr io.Writer) int {
	var run func(args []string, stdout, stderr io.Writer) int
	if len(args) >= 2 {
		run = map[string]func([]string, io.Writer, io.Writer) int{
			"init": certInit, "ca": certCA, "server": certServer,
		}[args[1]]
	}
	if run == nil {
		fmt.Fprintf(stderr, "partition: usage: %s\n       %s\n       %s\n", certInitUsage, certCAUsage, certServerUsage)
		return 2
	}
	return run(args[2:], stdout, stderr)
}

func certInit(args []string, stdout, stderr io.Writer) int {
	flags := newCertFlags("cert init", stderr)
	host := flags.String("host", "", "the host name or IP address workers reach server at (required)")
	certPath := flags.String("cert", "dispatcher.crt", "where to write the certificate")
	keyPath := flags.String("key", "dispatcher.key", "where to write the key, mode 0600")
	keep := flags.Bool("keep", false, "leave a certificate and key that are there as they are")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *host == "" {
		fmt.Fprintf(stderr, "partition: usage: %s\n", certInitUsage)
		return 2
	}
	if *keep {
		if pair, err := tls.LoadX509KeyPair(*certPath, *keyPath); err == nil {
			fmt.Fprintln(stdout, dispatcher.Fingerprint(pair.Certificate[0]))
			fmt.Fprintf(stderr, "Kept %s and %s.\n", *certPath, *keyPath)
			return 0
		}
	}
	fingerprint, err := dispatcher.WriteCert(*host, *certPath, *keyPath, time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, fingerprint)
	fmt.Fprintf(stderr, "Wrote %s and %s for %s. Workers pin the fingerprint above.\n", *certPath, *keyPath, *host)
	return 0
}

func certCA(args []string, stdout, stderr io.Writer) int {
	flags := newCertFlags("cert ca", stderr)
	host := flags.String("host", "", "the only host name or IP address the CA may sign for (required)")
	certPath := flags.String("ca-cert", "ca.crt", "where to write the certificate of the CA")
	keyPath := flags.String("ca-key", "ca.key", "where to write the key of the CA, mode 0600")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *host == "" {
		fmt.Fprintf(stderr, "partition: usage: %s\n", certCAUsage)
		return 2
	}
	fingerprint, err := dispatcher.WriteCA(*host, *certPath, *keyPath, time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, fingerprint)
	fmt.Fprintf(stderr, "Wrote %s and %s for %s. Install %s on each device; %s stays on server.\n",
		*certPath, *keyPath, *host, *certPath, *keyPath)
	return 0
}

func certServer(args []string, stdout, stderr io.Writer) int {
	flags := newCertFlags("cert server", stderr)
	caCertPath := flags.String("ca-cert", "ca.crt", "the certificate of the CA")
	caKeyPath := flags.String("ca-key", "ca.key", "the key of the CA")
	certPath := flags.String("cert", "server.crt", "where to write the certificate")
	keyPath := flags.String("key", "server.key", "where to write the key, mode 0600")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintf(stderr, "partition: usage: %s\n", certServerUsage)
		return 2
	}
	fingerprint, err := dispatcher.WriteServerCert(*caCertPath, *caKeyPath, *certPath, *keyPath, time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, fingerprint)
	fmt.Fprintf(stderr, "Wrote %s and %s, signed by %s. No device has to be changed.\n", *certPath, *keyPath, *caCertPath)
	return 0
}

func newCertFlags(name string, stderr io.Writer) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	return flags
}
