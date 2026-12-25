// Package webauth checks the access token a person signs in to the web app
// with (ADR 0007). It only validates: it issues no token and knows no identity
// provider by name. The JSON Web Token and the key set are read and checked by
// github.com/go-jose/go-jose.
package webauth

import (
	"context"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

const (
	// Leeway is the difference of the clocks that is tolerated.
	Leeway = 30 * time.Second
	// RetryAfter is the shortest time between two reads of the keys.
	RetryAfter = 30 * time.Second
	// MaxAge is how long read keys are trusted before they are read again, so
	// that a key the provider withdrew does not stay.
	MaxAge = 10 * time.Minute

	fetchTimeout = 10 * time.Second
	maxKeysBytes = 1 << 20
)

// The roles of a person, as partition names them whatever the provider calls
// them.
const (
	RoleAdmin    = "admin"
	RoleOperator = "operator"
	// RolePromptEditor changes the prompts of the roles; no other role does.
	RolePromptEditor = "prompt_editor"
)

// The reasons a token is refused for, as they are logged.
const (
	ReasonExpired          = "expired"
	ReasonNotYetValid      = "not_yet_valid"
	ReasonWrongIssuer      = "wrong_issuer"
	ReasonWrongAudience    = "wrong_audience"
	ReasonWrongAlgorithm   = "wrong_algorithm"
	ReasonInvalidSignature = "invalid_signature"
	ReasonUnknownKey       = "unknown_key"
	ReasonMalformed        = "malformed"
	ReasonMissingClaim     = "missing_claim"
)

// Refusal is a token that is not accepted. It never holds the token.
type Refusal struct{ Reason string }

func (r *Refusal) Error() string { return "webauth: token refused: " + r.Reason }

// ErrKeysUnavailable says that the keys of the provider cannot be read, so no
// verdict on the token is possible.
var ErrKeysUnavailable = errors.New("webauth: the keys cannot be read")

// Options configure a Verifier.
type Options struct {
	// Issuer is the iss a token must have, Audience an aud it must contain.
	Issuer   string
	Audience string
	// KeysURL is the HTTPS address of the key set of the issuer.
	KeysURL string
	// Roots verify the certificate of KeysURL; nil is the roots of the system.
	Roots *x509.CertPool
	// RolesClaim names the claim that lists the roles of a person: the name of
	// a claim, else a path of names joined by dots into objects.
	RolesClaim string
	// AdminRole and OperatorRole are the names the two roles have in it.
	AdminRole    string
	OperatorRole string
	// PromptEditorRole is that of RolePromptEditor; empty gives it to nobody.
	PromptEditorRole string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Account is what a verified token says.
type Account struct {
	// Sub is the id of the account at the provider.
	Sub string
	// Roles are those of RoleAdmin, RoleOperator and RolePromptEditor the
	// account has.
	Roles []string
	// Client is the client the token was made for, empty when it does not say.
	Client string
	// IssuedAt is when the token was made, zero when it does not say.
	IssuedAt time.Time
	// Expiry is when the token expires; it is accepted Leeway longer.
	Expiry time.Time
}

// Verifier checks access tokens and caches the keys.
type Verifier struct {
	opts   Options
	client *http.Client

	// fetching is held while the keys are read, mu only to look at them, so
	// that a token of a cached key never waits for the provider.
	fetching sync.Mutex
	mu       sync.RWMutex
	keys     map[string]*rsa.PublicKey
	readAt   time.Time // of keys
	triedAt  time.Time // of the last read
	failed   error     // of the last read
}

// New returns a verifier. It reads no keys yet.
func New(opts Options) (*Verifier, error) {
	if opts.Issuer == "" || opts.Audience == "" || !strings.HasPrefix(opts.KeysURL, "https://") {
		return nil, errors.New("webauth: issuer, audience and an https address of the keys are required")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: opts.Roots, MinVersion: tls.VersionTLS12}
	return &Verifier{opts: opts, client: &http.Client{
		Transport: transport,
		Timeout:   fetchTimeout,
		// A redirect could lead off HTTPS.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// Verify checks signature, algorithm (RS256 only), issuer, audience, expiry
// and subject of a token. A token that fails is a *Refusal; keys that cannot
// be read are ErrKeysUnavailable.
func (v *Verifier) Verify(token string) (Account, error) {
	parsed, err := jwt.ParseSigned(token, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil {
		var algorithm *jose.ErrUnexpectedSignatureAlgorithm
		if errors.As(err, &algorithm) || unsigned(token) {
			return Account{}, &Refusal{ReasonWrongAlgorithm}
		}
		return Account{}, &Refusal{ReasonMalformed}
	}
	if len(parsed.Headers) != 1 || parsed.Headers[0].KeyID == "" {
		return Account{}, &Refusal{ReasonUnknownKey}
	}
	key, err := v.key(parsed.Headers[0].KeyID)
	if err != nil {
		return Account{}, err
	}
	var claims jwt.Claims
	var all map[string]any
	if err := parsed.Claims(key, &claims, &all); err != nil {
		if errors.Is(err, jose.ErrCryptoFailure) {
			return Account{}, &Refusal{ReasonInvalidSignature}
		}
		return Account{}, &Refusal{ReasonMalformed}
	}
	if claims.Expiry == nil || strings.TrimSpace(claims.Subject) == "" {
		return Account{}, &Refusal{ReasonMissingClaim}
	}
	err = claims.ValidateWithLeeway(jwt.Expected{
		Issuer: v.opts.Issuer, AnyAudience: jwt.Audience{v.opts.Audience}, Time: v.opts.Now(),
	}, Leeway)
	switch {
	case errors.Is(err, jwt.ErrExpired):
		return Account{}, &Refusal{ReasonExpired}
	case errors.Is(err, jwt.ErrNotValidYet), errors.Is(err, jwt.ErrIssuedInTheFuture):
		return Account{}, &Refusal{ReasonNotYetValid}
	case errors.Is(err, jwt.ErrInvalidIssuer):
		return Account{}, &Refusal{ReasonWrongIssuer}
	case errors.Is(err, jwt.ErrInvalidAudience):
		return Account{}, &Refusal{ReasonWrongAudience}
	case err != nil:
		return Account{}, &Refusal{ReasonMalformed}
	}
	account := Account{Sub: claims.Subject, Roles: v.roles(all), Client: client(all), Expiry: claims.Expiry.Time()}
	if claims.IssuedAt != nil {
		account.IssuedAt = claims.IssuedAt.Time()
	}
	return account, nil
}

// unsigned reports whether a token names the algorithm none, which the parser
// reports as malformed.
func unsigned(token string) bool {
	head, _, _ := strings.Cut(token, ".")
	data, err := base64.RawURLEncoding.DecodeString(head)
	var h struct {
		Alg string `json:"alg"`
	}
	return err == nil && json.Unmarshal(data, &h) == nil && strings.EqualFold(h.Alg, "none")
}

// client is the client of a token, as the providers name it: azp, else
// client_id (RFC 9068), else appid.
func client(claims map[string]any) string {
	for _, name := range []string{"azp", "client_id", "appid"} {
		if id, _ := claims[name].(string); id != "" {
			return id
		}
	}
	return ""
}

// roles picks the roles of partition out of the claim of the roles.
func (v *Verifier) roles(claims map[string]any) []string {
	value, ok := claims[v.opts.RolesClaim]
	if !ok {
		value = claims
		for name := range strings.SplitSeq(v.opts.RolesClaim, ".") {
			object, _ := value.(map[string]any)
			value = object[name]
		}
	}
	list, _ := value.([]any)
	roles := []string{}
	if slices.Contains(list, any(v.opts.AdminRole)) {
		roles = append(roles, RoleAdmin)
	}
	if slices.Contains(list, any(v.opts.OperatorRole)) {
		roles = append(roles, RoleOperator)
	}
	if v.opts.PromptEditorRole != "" && slices.Contains(list, any(v.opts.PromptEditorRole)) {
		roles = append(roles, RolePromptEditor)
	}
	return roles
}

// cached is the key of an id, while the keys are not too old.
func (v *Verifier) cached(id string) *rsa.PublicKey {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.opts.Now().Sub(v.readAt) >= MaxAge {
		return nil
	}
	return v.keys[id]
}

// key returns the key of an id. It reads the keys again for an id it does not
// have and for keys that are too old, at most once in RetryAfter.
func (v *Verifier) key(id string) (*rsa.PublicKey, error) {
	if key := v.cached(id); key != nil {
		return key, nil
	}
	v.fetching.Lock()
	defer v.fetching.Unlock()
	if key := v.cached(id); key != nil {
		return key, nil
	}
	if now := v.opts.Now(); v.triedAt.IsZero() || now.Sub(v.triedAt) >= RetryAfter {
		keys, err := v.fetch()
		v.mu.Lock()
		v.triedAt, v.failed = now, err
		if err == nil {
			v.keys, v.readAt = keys, now
		}
		v.mu.Unlock()
	}
	if key := v.cached(id); key != nil {
		return key, nil
	}
	if v.failed != nil {
		return nil, fmt.Errorf("%w: %w", ErrKeysUnavailable, v.failed)
	}
	return nil, &Refusal{ReasonUnknownKey}
}

// fetch reads the RSA signing keys of the key set. It has a timeout of its
// own: a request that ends does not spoil the read for the others.
func (v *Verifier) fetch() (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, v.opts.KeysURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: status %d", v.opts.KeysURL, resp.StatusCode)
	}
	// Key by key: one of a kind the library does not know spoils the others
	// otherwise.
	var set struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxKeysBytes)).Decode(&set); err != nil {
		return nil, fmt.Errorf("GET %s: %w", v.opts.KeysURL, err)
	}
	keys := map[string]*rsa.PublicKey{}
	for _, raw := range set.Keys {
		var k jose.JSONWebKey
		if k.UnmarshalJSON(raw) != nil {
			continue
		}
		key, ok := k.Key.(*rsa.PublicKey)
		if ok && k.KeyID != "" && (k.Use == "" || k.Use == "sig") && (k.Algorithm == "" || k.Algorithm == string(jose.RS256)) {
			keys[k.KeyID] = key
		}
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("GET %s: the key set holds no RS256 signing key", v.opts.KeysURL)
	}
	return keys, nil
}
