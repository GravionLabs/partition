package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/GravionLabs/partition/internal/restart"
)

// errWebFlags refuses a part of the flags of the web app.
var errWebFlags = errors.New("--web-listen, --web-cert and --web-key go together: all three or none")

// dispatchFlags are the flags of partition dispatch.
type dispatchFlags struct {
	listen, config, cert, key  string
	webListen, webCert, webKey string
	// reconcile is zero without its flag.
	reconcile time.Duration
	pidFile   string
	viewer    logFlags
}

// web reports whether the web app is served; its three flags go together.
func (f *dispatchFlags) web() bool { return f.webListen != "" }

// parseDispatchFlags reads and checks the flags. It reports false when they are
// refused, with the reason on stderr.
func parseDispatchFlags(args []string, stderr io.Writer) (*dispatchFlags, bool) {
	flags := flag.NewFlagSet("dispatch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	listen := flags.String("listen", "", "the LAN address to listen on, host:port (required)")
	configPath := flags.String("config", "", "partition.yaml (required)")
	certPath := flags.String("cert", "", "the TLS certificate in PEM (required)")
	keyPath := flags.String("key", "", "the key of the certificate in PEM (required)")
	reconcile := flags.Duration("reconcile", 0, "the interval of the GitHub reader (default 5m, or github.reconcile)")
	webListen := flags.String("web-listen", "", "the LAN address of the web app, host:port")
	webCert := flags.String("web-cert", "", "the TLS certificate of the web app in PEM")
	webKey := flags.String("web-key", "", "the key of --web-cert in PEM")
	pidFile := flags.String("pid-file", "", "write the process id here, for partition restart")
	viewer := addLogFlags(flags)
	if err := flags.Parse(args); err != nil {
		return nil, false
	}
	f := dispatchFlags{
		listen: *listen, config: *configPath, cert: *certPath, key: *keyPath,
		webListen: *webListen, webCert: *webCert, webKey: *webKey,
		reconcile: *reconcile, pidFile: *pidFile, viewer: viewer,
	}
	if flags.NArg() != 0 || f.listen == "" || f.config == "" || f.cert == "" || f.key == "" {
		fmt.Fprintln(stderr, "partition: usage: partition dispatch --listen <addr> --config <file> --cert <file> --key <file> [--web-listen <addr> --web-cert <file> --web-key <file>] [--pid-file <file>] "+logUsage)
		return nil, false
	}
	set := map[string]bool{}
	flags.Visit(func(given *flag.Flag) { set[given.Name] = true })
	if err := f.check(set); err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return nil, false
	}
	return &f, true
}

// check refuses flags that do not go together; set names the given ones.
func (f *dispatchFlags) check(set map[string]bool) error {
	if set["reconcile"] && f.reconcile <= 0 {
		return fmt.Errorf("--reconcile %s is not positive", f.reconcile)
	}
	if err := checkListen("--listen", f.listen); err != nil {
		return err
	}
	if set["web-listen"] || set["web-cert"] || set["web-key"] {
		if f.webListen == "" || f.webCert == "" || f.webKey == "" {
			return errWebFlags
		}
		if err := checkListen("--web-listen", f.webListen); err != nil {
			return err
		}
	}
	if err := f.viewer.check(); err != nil {
		return err
	}
	_, err := restart.OwnService()
	return err
}

// checkListen refuses an address of a flag that listens on every interface:
// the dispatcher listens only on the LAN address of server.
func checkListen(flagName, addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%s %q: %w", flagName, addr, err)
	}
	if host == "" {
		return fmt.Errorf("%s %q names no host; give the LAN address of server", flagName, addr)
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		return fmt.Errorf("%s %q listens on every interface; give the LAN address of server", flagName, addr)
	}
	return nil
}
