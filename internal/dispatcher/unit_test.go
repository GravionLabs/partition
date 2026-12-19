package dispatcher

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestLoadConfig(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	c, err := LoadConfig(write("ok.json", `{"request_timeout":"45s"}`))
	if err != nil {
		t.Fatal(err)
	}
	if time.Duration(c.RequestTimeout) != 45*time.Second {
		t.Errorf("request_timeout = %v", time.Duration(c.RequestTimeout))
	}
	if c, err := LoadConfig(write("empty.json", `{}`)); err != nil || c.RequestTimeout != 0 {
		t.Errorf("empty config = %+v, %v", c, err)
	}
	refused := map[string]string{
		"unknown field":     `{"request_timeot":"45s"}`,
		"number":            `{"request_timeout":45}`,
		"not a duration":    `{"request_timeout":"soon"}`,
		"negative":          `{"request_timeout":"-1s"}`,
		"two values":        `{} {}`,
		"not a JSON object": `[]`,
		"flow without user": `{"flow":{"base":"main"}}`,
		"flow without base": `{"flow":{"user":"owner"}}`,
		"unknown merge":     `{"flow":{"user":"owner","base":"main","merge_method":"octopus"}}`,
		"negative timeout":  `{"flow":{"user":"owner","base":"main","checks_timeout_minutes":-1}}`,
	}
	for name, content := range refused {
		if _, err := LoadConfig(write(strings.ReplaceAll(name, " ", "_")+".json", content)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := LoadConfig(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("a missing file was accepted")
	}
	example, err := LoadConfig("../../deploy/dispatch.example.json")
	if err != nil {
		t.Errorf("the example config: %v", err)
	}
	if example.Flow == nil || example.Flow.User != "owner" || example.Flow.Base != "release/next" {
		t.Errorf("the example config has no flow section: %+v", example.Flow)
	}
	if p := example.Flow.Policy(); p.MergeMethod != "squash" || p.ChecksTimeoutMinutes != 60 {
		t.Errorf("the example policy merges with %q after %d minutes", p.MergeMethod, p.ChecksTimeoutMinutes)
	}
	set, err := LoadConfig(write("merge.json", `{"flow":{"user":"owner","base":"main","merge_method":"rebase","checks_timeout_minutes":15}}`))
	if err != nil {
		t.Fatal(err)
	}
	if p := set.Flow.Policy(); p.MergeMethod != "rebase" || p.ChecksTimeoutMinutes != 15 || p.MergeAttempts != 3 {
		t.Errorf("policy %+v", p)
	}
}

func TestGenerateCertIsSelfSignedForTheHost(t *testing.T) {
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	for _, host := range []string{"server.lan", "192.168.1.10"} {
		certPEM, keyPEM, err := GenerateCert(host, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
			t.Fatalf("%s: the pair does not match: %v", host, err)
		}
		block, _ := pem.Decode(certPEM)
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		if err := cert.VerifyHostname(host); err != nil {
			t.Errorf("%s: %v", host, err)
		}
		if err := cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature); err != nil {
			t.Errorf("%s: not self-signed: %v", host, err)
		}
		if !cert.NotAfter.After(now.Add(365 * 24 * time.Hour)) {
			t.Errorf("%s: expires %v", host, cert.NotAfter)
		}
	}
	if _, _, err := GenerateCert("", now); err == nil {
		t.Error("a certificate without a host was made")
	}
}

func TestWriteCertWritesTheKeyPrivatelyAndNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "d.crt"), filepath.Join(dir, "d.key")
	fingerprint, err := WriteCert("server.lan", certPath, keyPath, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("key mode = %o, want 600", mode)
	}
	data, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	sum := sha256.Sum256(block.Bytes)
	if want := "sha256:" + hex.EncodeToString(sum[:]); fingerprint != want {
		t.Errorf("fingerprint = %s, want %s", fingerprint, want)
	}
	if _, err := WriteCert("server.lan", certPath, filepath.Join(dir, "other.key"), time.Now()); err == nil {
		t.Error("an existing certificate was overwritten")
	}
	if _, err := os.Stat(filepath.Join(dir, "other.key")); !os.IsNotExist(err) {
		t.Error("a failed write left a key behind")
	}
	again, _ := os.ReadFile(certPath)
	if string(again) != string(data) {
		t.Error("the certificate changed")
	}
}

func TestLeaseRefAcceptsOnlyIssuedIDs(t *testing.T) {
	ref, ok := leaseRef(protocol.Lease{LeaseID: "lease-31", FencingToken: 7})
	if !ok || ref != (store.LeaseRef{LeaseID: 31, FencingToken: 7}) {
		t.Errorf("lease-31 = %+v, %v", ref, ok)
	}
	for _, id := range []string{"31", "lease-", "lease-x", "lease--1", "lease-0", "lease-031", "lease-99999999999999999999", "Lease-31"} {
		if _, ok := leaseRef(protocol.Lease{LeaseID: id, FencingToken: 1}); ok {
			t.Errorf("%q was accepted", id)
		}
	}
}

func TestNewNeedsAStore(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Error("a server without a store was made")
	}
}
