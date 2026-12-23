// Package webauthtest is an issuer of access tokens for tests: a key set over
// HTTPS and tokens signed for it.
package webauthtest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// Audience is the audience of the tokens of an Issuer.
const Audience = "partition"

// Issuer serves the key set of a test and signs tokens.
type Issuer struct {
	// URL is the iss of the tokens, KeysURL the address of the key set.
	URL     string
	KeysURL string
	// Key signs under the id KeyID.
	Key   *rsa.PrivateKey
	KeyID string

	t      *testing.T
	server *httptest.Server
	mu     sync.Mutex
	keys   []jose.JSONWebKey
	down   bool
	reads  int
}

// New starts an issuer with one key.
func New(t *testing.T) *Issuer {
	t.Helper()
	i := &Issuer{t: t, KeyID: "key-1", Key: NewKey(t)}
	i.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		i.mu.Lock()
		defer i.mu.Unlock()
		i.reads++
		if i.down {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: i.keys})
	}))
	t.Cleanup(i.server.Close)
	i.URL = i.server.URL + "/realm"
	i.KeysURL = i.server.URL + "/keys"
	i.Publish(i.KeyID, i.Key)
	return i
}

// NewKey makes an RSA key.
func NewKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// Publish adds a key to the key set.
func (i *Issuer) Publish(id string, key *rsa.PrivateKey) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.keys = append(i.keys, jose.JSONWebKey{Key: &key.PublicKey, KeyID: id, Algorithm: "RS256", Use: "sig"})
}

// SetDown makes the key set answer with an error, or work again.
func (i *Issuer) SetDown(down bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.down = down
}

// Reads counts the requests for the key set.
func (i *Issuer) Reads() int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.reads
}

// Roots trusts the certificate of the issuer.
func (i *Issuer) Roots() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(i.server.Certificate())
	return pool
}

// CAFile writes the certificate of the issuer to a file.
func (i *Issuer) CAFile() string {
	i.t.Helper()
	path := filepath.Join(i.t.TempDir(), "issuer-ca.pem")
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: i.server.Certificate().Raw})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		i.t.Fatal(err)
	}
	return path
}

// Claims are those of a good token of sub at now.
func (i *Issuer) Claims(sub string, now time.Time) map[string]any {
	return map[string]any{
		"iss": i.URL, "aud": Audience, "sub": sub,
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	}
}

// Token is a good token of sub at now; with replaces claims, and a nil value
// leaves one out.
func (i *Issuer) Token(sub string, now time.Time, with map[string]any) string {
	i.t.Helper()
	claims := i.Claims(sub, now)
	maps.Copy(claims, with)
	maps.DeleteFunc(claims, func(_ string, v any) bool { return v == nil })
	return i.Sign(jose.RS256, i.Key, i.KeyID, claims)
}

// Sign signs claims with any algorithm and key.
func (i *Issuer) Sign(alg jose.SignatureAlgorithm, key any, keyID string, claims map[string]any) string {
	i.t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: key},
		(&jose.SignerOptions{}).WithHeader("kid", keyID))
	if err != nil {
		i.t.Fatal(err)
	}
	token, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		i.t.Fatal(err)
	}
	return token
}
