package main

import (
	"io"
	"net"
	"net/url"
	"os"
	"testing"
	"time"
)

// TestDatabaseReachable proves the switch of the gate: it is skipped without
// PARTITION_TEST_DATABASE_URL, and with it a Postgres server must answer.
func TestDatabaseReachable(t *testing.T) {
	t.Parallel()
	raw := os.Getenv("PARTITION_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("PARTITION_TEST_DATABASE_URL is not set")
	}
	u, err := url.Parse(raw)
	if err != nil {
		// The error of url.Parse repeats the URL with its password.
		t.Fatal("PARTITION_TEST_DATABASE_URL is not a URL")
	}
	conn, err := net.DialTimeout("tcp", u.Host, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}

	// SSLRequest of the Postgres protocol: a server answers S or N.
	if _, err := conn.Write([]byte{0, 0, 0, 8, 0x04, 0xd2, 0x16, 0x2f}); err != nil {
		t.Fatal(err)
	}
	answer := make([]byte, 1)
	if _, err := io.ReadFull(conn, answer); err != nil {
		t.Fatal(err)
	}
	if answer[0] != 'S' && answer[0] != 'N' {
		t.Fatalf("answer to SSLRequest = %q, want S or N", answer)
	}
}
