package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"strings"

	"github.com/GravionLabs/partition/internal/mcp"
	"github.com/GravionLabs/partition/internal/pinned"
	"github.com/GravionLabs/partition/internal/worker"
)

const mcpUsage = "partition mcp --dispatcher <url> --token-file <file> --fingerprint <sha256:...>"

// mcpCommand is an MCP server over stdio that answers from the read side.
// stdout takes nothing but messages of the protocol.
func mcpCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("mcp", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dispatcher := flags.String("dispatcher", "", "the https URL of the dispatcher (required)")
	tokenFile := flags.String("token-file", "", "the file with the read token, mode 0600 (required)")
	fingerprint := flags.String("fingerprint", "", "the pinned certificate, sha256:<64 hex> (required)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	// No message repeats an argument: a token may have been typed in its place.
	switch {
	case flags.NArg() != 0 || *dispatcher == "" || *tokenFile == "" || *fingerprint == "":
		fmt.Fprintln(stderr, "partition: usage: "+mcpUsage)
		return 2
	case !fingerprintForm.MatchString(*fingerprint):
		fmt.Fprintln(stderr, "partition: --fingerprint must be sha256: and 64 lowercase hex digits")
		return 2
	}
	token, err := worker.ReadToken(*tokenFile)
	if err != nil {
		// The path of a file error is the value of --token-file.
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			err = fmt.Errorf("token file: %s: %w", pathErr.Op, pathErr.Err)
		}
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	base, client, err := pinned.Client(*dispatcher, *fingerprint, statusTimeout)
	if err == nil {
		server := mcp.New(mcp.Options{Version: version, Dispatcher: base, Client: client, Token: token})
		err = server.Serve(context.Background(), stdin, stdout)
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %s\n", strings.ReplaceAll(err.Error(), token, "[token]"))
		return 1
	}
	return 0
}
