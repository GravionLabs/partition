package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/GravionLabs/partition/internal/signin"
)

const (
	loginUsage  = "partition login --web <url> [--ca-file <file>] [--login-file <file>]"
	logoutUsage = "partition logout [--login-file <file>]"
)

// loginCommand signs a person in with the device flow (ADR 0007).
func loginCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("login", flag.ContinueOnError)
	flags.SetOutput(stderr)
	web := flags.String("web", "", "the https URL of the web listener of the dispatcher (required)")
	caFile := flags.String("ca-file", "", "the certificate of the CA of partition, ca.crt")
	file := flags.String("login-file", "", "where the sign-in is kept, mode 0600")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *web == "" {
		fmt.Fprintln(stderr, "partition: usage: "+loginUsage)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	path, err := loginFile(*file)
	if err == nil {
		err = signin.Login(ctx, signin.LoginOptions{Web: *web, CAFile: *caFile, File: path, Out: stdout})
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	return 0
}

// logoutCommand ends the sign-in at the provider and removes its file.
func logoutCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("logout", flag.ContinueOnError)
	flags.SetOutput(stderr)
	file := flags.String("login-file", "", "where the sign-in is kept")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "partition: usage: "+logoutUsage)
		return 2
	}
	path, err := loginFile(*file)
	if err == nil {
		err = signin.Logout(context.Background(), path)
	}
	switch {
	case errors.Is(err, signin.ErrNotSignedIn):
		fmt.Fprintln(stdout, "Nobody is signed in.")
	case err != nil:
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	default:
		fmt.Fprintln(stdout, "Signed out.")
	}
	return 0
}

func loginFile(given string) (string, error) {
	if given != "" {
		return given, nil
	}
	return signin.DefaultFile()
}
