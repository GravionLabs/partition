package update

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/update/testdata/updatetest"
)

// A real attestation, checked with the trust root of the binary: the provenance
// of gh_2.108.0_linux_386.tar.gz of cli/cli, as gh attestation download wrote it.
func TestSignatureOfARecordedAttestation(t *testing.T) {
	t.Parallel()
	recorded, err := os.ReadFile("testdata/cli_provenance.sigstore.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	digest, err := hex.DecodeString("d49bb99ea094b012a1581b318b393c405cca8ff6e3b7f062cfe5678b8bd7ecaf")
	if err != nil {
		t.Fatal(err)
	}
	cli := signer{repository: "https://github.com/cli/cli", workflow: ".github/workflows/deployment.yml", ref: "refs/heads/trunk"}
	if err := (Signature{}).check(digest, recorded, cli); err != nil {
		t.Errorf("its own workflow is refused: %v", err)
	}
	if err := (Signature{}).check(digest, recorded, releaseSigner); err == nil {
		t.Error("it passes as a release of partition")
	}
	digest[0]++
	if err := (Signature{}).check(digest, recorded, cli); err == nil {
		t.Error("it passes for another file")
	}
}

func TestCheckFile(t *testing.T) {
	t.Parallel()
	sigstore := updatetest.New(t)
	path := filepath.Join(t.TempDir(), "partition")
	content := []byte("installed")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	check := Signature{Trusted: sigstore}
	good := sigstore.Attest(t, updatetest.Release(), []byte("an archive"), content)
	foreign := updatetest.Release()
	foreign.Repository = "https://github.com/someone/partition"

	// Several bundles: one that fits is enough.
	both := append(sigstore.Attest(t, foreign, content), good...)
	for name, attestation := range map[string][]byte{"one": good, "second of two": both} {
		if err := check.CheckFile(path, attestation); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	claims := func(change func(*updatetest.Claims)) []byte {
		c := updatetest.Release()
		change(&c)
		return sigstore.Attest(t, c, content)
	}
	for name, attestation := range map[string][]byte{
		"another repository": claims(func(c *updatetest.Claims) { c.Repository = foreign.Repository }),
		"another workflow":   claims(func(c *updatetest.Claims) { c.Workflow = ".github/workflows/ci.yml" }),
		"another branch":     claims(func(c *updatetest.Claims) { c.Ref = "refs/heads/release/next" }),
		"another file":       sigstore.Attest(t, updatetest.Release(), []byte("other")),
		"another Sigstore":   updatetest.New(t).Attest(t, updatetest.Release(), content),
		"empty":              nil,
		"no JSON":            []byte("x"),
		"no bundle":          []byte("{}"),
	} {
		if err := check.CheckFile(path, attestation); err == nil {
			t.Errorf("%s passes", name)
		}
	}
	// The trust root of the binary knows nothing of the one of the test.
	if err := (Signature{}).CheckFile(path, good); err == nil || strings.Contains(err.Error(), "trust root of this binary") {
		t.Errorf("err = %v", err)
	}
	if err := check.CheckFile(path+"-missing", good); err == nil {
		t.Error("a missing file passes")
	}
}

// The tests of the command link a trust root into a binary.
func TestALinkedTrustRootReplacesTheOneOfTheBinary(t *testing.T) {
	sigstore := updatetest.New(t)
	path := filepath.Join(t.TempDir(), "partition")
	if err := os.WriteFile(path, []byte("installed"), 0o600); err != nil {
		t.Fatal(err)
	}
	attestation := sigstore.Attest(t, updatetest.Release(), []byte("installed"))
	if linkedRoot != "" {
		t.Fatal("a trust root is linked without a flag")
	}
	t.Cleanup(func() { linkedRoot = "" })
	linkedRoot = sigstore.Root(t)
	if err := (Signature{}).CheckFile(path, attestation); err != nil {
		t.Error(err)
	}
	linkedRoot = "?"
	if err := (Signature{}).CheckFile(path, attestation); err == nil {
		t.Error("a broken trust root lets it pass")
	}
}
