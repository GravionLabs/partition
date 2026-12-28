package update

// A signature is a GitHub artifact attestation: a Sigstore bundle that says
// which workflow of which repository built a file, from which branch. This file
// checks a file against one. It knows neither releases nor the network.

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/fulcio/certificate"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/verify"
)

// trustedRootJSON is the trust root of the public good instance of Sigstore, as
// gh attestation trusted-root wrote it. It is part of the binary so that a
// check needs no further server.
//
//go:embed trustedroot.json
var trustedRootJSON []byte

// linkedRoot replaces trustedRootJSON, in base64. No release sets it; the tests
// of the command do when they link a binary.
var linkedRoot string

func trustRoot() ([]byte, error) {
	if linkedRoot == "" {
		return trustedRootJSON, nil
	}
	return base64.StdEncoding.DecodeString(linkedRoot)
}

// signer is the workflow a file has to be of.
type signer struct{ repository, workflow, ref string }

// releaseSigner is the only one partition accepts.
var releaseSigner = signer{
	repository: "https://github.com/GravionLabs/partition",
	workflow:   ".github/workflows/release.yml",
	ref:        "refs/heads/main",
}

const actionsIssuer = "https://token.actions.githubusercontent.com"

// Signature checks files against attestations. The zero value trusts Sigstore
// as this binary knows it; no network is used.
type Signature struct {
	// Trusted replaces the trust root of the binary.
	Trusted root.TrustedMaterial
}

// CheckFile checks that attestation holds a signature of the file at path by
// release.yml on main of GravionLabs/partition. attestation is one bundle or
// several, one a line, as a release or gh attestation download has them.
func (s Signature) CheckFile(path string, attestation []byte) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	return s.check(hash.Sum(nil), attestation, releaseSigner)
}

// check passes when one of the bundles of attestation is a signature of the
// SHA-256 digest by who.
func (s Signature) check(digest, attestation []byte, who signer) error {
	trusted := s.Trusted
	if trusted == nil {
		data, err := trustRoot()
		if err != nil {
			return fmt.Errorf("the trust root of this binary: %w", err)
		}
		parsed, err := root.NewTrustedRootFromJSON(data)
		if err != nil {
			return fmt.Errorf("the trust root of this binary: %w", err)
		}
		trusted = parsed
	}
	verifier, err := verify.NewVerifier(trusted, verify.WithSignedCertificateTimestamps(1),
		verify.WithTransparencyLog(1), verify.WithObserverTimestamps(1))
	if err != nil {
		return err
	}
	identity, err := who.identity()
	if err != nil {
		return err
	}
	policy := verify.NewPolicy(verify.WithArtifactDigest("sha256", digest), verify.WithCertificateIdentity(identity))

	var first error
	for bundles := json.NewDecoder(bytes.NewReader(attestation)); ; {
		var raw json.RawMessage
		err := bundles.Decode(&raw)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("the attestation cannot be read: %w", err)
		}
		var b bundle.Bundle
		if err = b.UnmarshalJSON(raw); err == nil {
			_, err = verifier.Verify(&b, policy)
		}
		if err == nil {
			return nil
		}
		if first == nil {
			first = err
		}
	}
	if first == nil {
		return errors.New("the attestation is empty")
	}
	return first
}

// identity is what the certificate of a signature by who says.
func (who signer) identity() (verify.CertificateIdentity, error) {
	san, err := verify.NewSANMatcher(who.repository+"/"+who.workflow+"@"+who.ref, "")
	if err != nil {
		return verify.CertificateIdentity{}, err
	}
	issuer, err := verify.NewIssuerMatcher(actionsIssuer, "")
	if err != nil {
		return verify.CertificateIdentity{}, err
	}
	// The repository apart from the workflow: a workflow that another
	// repository calls is named, but built from that one.
	return verify.NewCertificateIdentity(san, issuer,
		certificate.Extensions{SourceRepositoryURI: who.repository, SourceRepositoryRef: who.ref})
}
