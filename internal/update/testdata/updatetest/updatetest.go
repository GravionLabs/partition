// Package updatetest signs files as GitHub and Sigstore do, with keys of its
// own, for the tests of the check of a signature. It lies below testdata so
// that ./... leaves it out: what it takes from sigstore-go to make a signature
// reaches openpgp, which the binary does not have and govulncheck refuses.
package updatetest

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"testing"
	"time"

	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	protobundle "github.com/sigstore/protobuf-specs/gen/pb-go/bundle/v1"
	protocommon "github.com/sigstore/protobuf-specs/gen/pb-go/common/v1"
	protodsse "github.com/sigstore/protobuf-specs/gen/pb-go/dsse"
	protorekor "github.com/sigstore/protobuf-specs/gen/pb-go/rekor/v1"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/testing/ca"
	"github.com/sigstore/sigstore-go/pkg/tlog"
	"google.golang.org/protobuf/encoding/protojson"
)

// Claims say what the certificate of a signature names.
type Claims struct{ Repository, Workflow, Ref string }

// Release are the claims of a release of partition.
func Release() Claims {
	return Claims{
		Repository: "https://github.com/GravionLabs/partition",
		Workflow:   ".github/workflows/release.yml",
		Ref:        "refs/heads/main",
	}
}

// Sigstore is one of a test. It is the trust root that accepts what it signs.
type Sigstore struct {
	*ca.VirtualSigstore
	authority *root.FulcioCertificateAuthority
	key       *ecdsa.PrivateKey // of the intermediate
	ctKey     *ecdsa.PrivateKey
}

// New makes a Sigstore with fresh keys.
func New(t testing.TB) *Sigstore {
	t.Helper()
	virtual, err := ca.NewVirtualSigstore()
	must(t, err)
	rootCert, rootKey, err := ca.GenerateRootCa()
	must(t, err)
	intermediate, key, err := ca.GenerateFulcioIntermediate(rootCert, rootKey)
	must(t, err)
	ctKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	return &Sigstore{VirtualSigstore: virtual, key: key, ctKey: ctKey, authority: &root.FulcioCertificateAuthority{
		Root: rootCert, Intermediates: []*x509.Certificate{intermediate},
		ValidityPeriodStart: time.Now().Add(-time.Hour), ValidityPeriodEnd: time.Now().Add(time.Hour),
	}}
}

// FulcioCertificateAuthorities is the authority of the certificates of s.
func (s *Sigstore) FulcioCertificateAuthorities() []root.CertificateAuthority {
	return []root.CertificateAuthority{s.authority}
}

// CTLogs is the log of the certificates of s.
func (s *Sigstore) CTLogs() map[string]*root.TransparencyLog {
	id := keyID(s.ctKey)
	return map[string]*root.TransparencyLog{hex.EncodeToString(id[:]): {
		ID: id[:], PublicKey: s.ctKey.Public(), HashFunc: crypto.SHA256,
		ValidityPeriodStart: time.Now().Add(-time.Hour), ValidityPeriodEnd: time.Now().Add(time.Hour),
	}}
}

// Root is the trust root of s as base64 of its JSON, to link into a binary.
func (s *Sigstore) Root(t testing.TB) string {
	t.Helper()
	logs := s.RekorLogs()
	for id, log := range logs {
		// The virtual one names it in hex, which the JSON would encode again.
		raw, err := hex.DecodeString(id)
		must(t, err)
		log.ID = raw
	}
	trusted, err := root.NewTrustedRoot(root.TrustedRootMediaType01, s.FulcioCertificateAuthorities(), s.CTLogs(),
		s.TimestampingAuthorities(), logs)
	must(t, err)
	data, err := trusted.MarshalJSON()
	must(t, err)
	return base64.StdEncoding.EncodeToString(data)
}

// Attest returns the bundle of an attestation of the files, one line of JSON.
func (s *Sigstore) Attest(t testing.TB, claims Claims, files ...[]byte) []byte {
	t.Helper()
	var subjects []map[string]any
	for i, f := range files {
		sum := sha256.Sum256(f)
		subjects = append(subjects, map[string]any{
			"name": fmt.Sprint("file", i), "digest": map[string]string{"sha256": hex.EncodeToString(sum[:])},
		})
	}
	statement, err := json.Marshal(map[string]any{
		"_type": "https://in-toto.io/Statement/v1", "predicateType": "https://slsa.dev/provenance/v1",
		"subject": subjects, "predicate": map[string]any{},
	})
	must(t, err)

	leaf, key := s.certificate(t, claims)
	const payloadType = "application/vnd.in-toto+json"
	sum := sha256.Sum256(dsse.PAE(payloadType, statement))
	signature, err := ecdsa.SignASN1(rand.Reader, key, sum[:])
	must(t, err)

	out, err := protojson.Marshal(&protobundle.Bundle{
		MediaType: "application/vnd.dev.sigstore.bundle.v0.3+json",
		VerificationMaterial: &protobundle.VerificationMaterial{
			Content: &protobundle.VerificationMaterial_Certificate{
				Certificate: &protocommon.X509Certificate{RawBytes: leaf.Raw},
			},
			TlogEntries: []*protorekor.TransparencyLogEntry{s.logEntry(t, leaf, statement, payloadType, signature)},
		},
		Content: &protobundle.Bundle_DsseEnvelope{DsseEnvelope: &protodsse.Envelope{
			Payload: statement, PayloadType: payloadType,
			Signatures: []*protodsse.Signature{{Sig: signature}},
		}},
	})
	must(t, err)
	return append(out, '\n')
}

// logEntry is the entry of the transparency log for a signature.
func (s *Sigstore) logEntry(t testing.TB, leaf *x509.Certificate, statement []byte, payloadType string, signature []byte) *protorekor.TransparencyLogEntry {
	t.Helper()
	envelope := &dsse.Envelope{
		PayloadType: payloadType, Payload: base64.StdEncoding.EncodeToString(statement),
		Signatures: []dsse.Signature{{Sig: base64.StdEncoding.EncodeToString(signature)}},
	}
	at := time.Now().Unix()
	entry, err := s.GenerateTlogEntry(leaf, envelope, signature, at, true)
	must(t, err)
	tle := entry.TransparencyLogEntry()
	tle.KindVersion = &protorekor.KindVersion{Kind: "dsse", Version: "0.0.1"}
	promise, err := s.RekorSignPayload(tlog.RekorPayload{
		Body:           base64.StdEncoding.EncodeToString(tle.CanonicalizedBody),
		IntegratedTime: at, LogIndex: tle.LogIndex, LogID: hex.EncodeToString(tle.LogId.KeyId),
	})
	must(t, err)
	tle.InclusionPromise = &protorekor.InclusionPromise{SignedEntryTimestamp: promise}
	return tle
}

// certificate is one of a workflow run, with the proof of the certificate log.
func (s *Sigstore) certificate(t testing.TB, claims Claims) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	san, err := url.Parse(claims.Repository + "/" + claims.Workflow + "@" + claims.Ref)
	must(t, err)
	extension := func(last int, value []byte) pkix.Extension {
		return pkix.Extension{Id: asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, last}, Value: value}
	}
	text := func(v string) []byte {
		der, err := asn1.MarshalWithParams(v, "utf8")
		must(t, err)
		return der
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), URIs: []*url.URL{san},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(10 * time.Minute),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
		ExtraExtensions: []pkix.Extension{
			extension(1, []byte("https://token.actions.githubusercontent.com")),
			extension(12, text(claims.Repository)),
			extension(14, text(claims.Ref)),
		},
	}
	parent := s.authority.Intermediates[0]
	sign := func() *x509.Certificate {
		der, err := x509.CreateCertificate(rand.Reader, template, parent, key.Public(), s.key)
		must(t, err)
		cert, err := x509.ParseCertificate(der)
		must(t, err)
		return cert
	}
	// The log signs the certificate without its proof, which is added then.
	template.ExtraExtensions = append(template.ExtraExtensions, s.proof(t, sign().RawTBSCertificate, parent))
	return sign(), key
}

// proof is the extension with a signed certificate timestamp (RFC 6962).
func (s *Sigstore) proof(t testing.TB, tbs []byte, parent *x509.Certificate) pkix.Extension {
	t.Helper()
	at := binary.BigEndian.AppendUint64(nil, uint64(time.Now().UnixMilli()))
	issuer := sha256.Sum256(parent.RawSubjectPublicKeyInfo)
	signed := append([]byte{0, 0}, at...) // version 1, certificate timestamp
	signed = append(signed, 0, 1)         // of a precertificate
	signed = append(signed, issuer[:]...)
	signed = append(signed, byte(len(tbs)>>16), byte(len(tbs)>>8), byte(len(tbs)))
	signed = append(append(signed, tbs...), 0, 0) // no extensions
	sum := sha256.Sum256(signed)
	signature, err := ecdsa.SignASN1(rand.Reader, s.ctKey, sum[:])
	must(t, err)

	id := keyID(s.ctKey)
	sct := append([]byte{0}, id[:]...)
	sct = append(append(sct, at...), 0, 0, 4, 3) // no extensions; SHA-256, ECDSA
	sct = binary.BigEndian.AppendUint16(sct, uint16(len(signature)))
	sct = append(sct, signature...)
	list := binary.BigEndian.AppendUint16(nil, uint16(len(sct)+2))
	list = binary.BigEndian.AppendUint16(list, uint16(len(sct)))
	value, err := asn1.Marshal(append(list, sct...))
	must(t, err)
	return pkix.Extension{Id: asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 11129, 2, 4, 2}, Value: value}
}

func keyID(key *ecdsa.PrivateKey) [sha256.Size]byte {
	der, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		panic(err)
	}
	return sha256.Sum256(der)
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
