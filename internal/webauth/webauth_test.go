package webauth_test

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/webauth"
	"github.com/GravionLabs/partition/internal/webauth/webauthtest"
	"github.com/go-jose/go-jose/v4"
)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func verifier(t *testing.T, issuer *webauthtest.Issuer, c *clock) *webauth.Verifier {
	t.Helper()
	v, err := webauth.New(webauth.Options{
		Issuer: issuer.URL, Audience: webauthtest.Audience, KeysURL: issuer.KeysURL, Roots: issuer.Roots(),
		RolesClaim: "realm_access.roles", AdminRole: "boss", OperatorRole: "hand", Now: c.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func reason(err error) string {
	var refused *webauth.Refusal
	if errors.As(err, &refused) {
		return refused.Reason
	}
	return ""
}

func TestVerify(t *testing.T) {
	issuer := webauthtest.New(t)
	c := &clock{now: time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)}
	now := c.Now()
	v := verifier(t, issuer, c)
	at := func(d time.Duration) int64 { return now.Add(d).Unix() }
	with := func(claims map[string]any) string { return issuer.Token("account-1", now, claims) }
	signed := func(alg jose.SignatureAlgorithm, key any) string {
		return issuer.Sign(alg, key, issuer.KeyID, issuer.Claims("account-1", now))
	}
	part := func(v any) string {
		data, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(data)
	}
	public, err := x509.MarshalPKIXPublicKey(&issuer.Key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	good := with(nil)

	for name, tc := range map[string]struct{ token, reason string }{
		"good":                 {good, ""},
		"audience in a list":   {with(map[string]any{"aud": []string{"other", "partition"}}), ""},
		"expired within 30s":   {with(map[string]any{"exp": at(-29 * time.Second)}), ""},
		"not yet within 30s":   {with(map[string]any{"nbf": at(29 * time.Second)}), ""},
		"expired":              {with(map[string]any{"exp": at(-31 * time.Second)}), webauth.ReasonExpired},
		"not yet valid":        {with(map[string]any{"nbf": at(31 * time.Second)}), webauth.ReasonNotYetValid},
		"issued in the future": {with(map[string]any{"iat": at(time.Minute)}), webauth.ReasonNotYetValid},
		"no expiry":            {with(map[string]any{"exp": nil}), webauth.ReasonMissingClaim},
		"no subject":           {with(map[string]any{"sub": nil}), webauth.ReasonMissingClaim},
		"empty subject":        {with(map[string]any{"sub": " "}), webauth.ReasonMissingClaim},
		"no issuer":            {with(map[string]any{"iss": nil}), webauth.ReasonWrongIssuer},
		"wrong issuer":         {with(map[string]any{"iss": issuer.URL + "/other"}), webauth.ReasonWrongIssuer},
		"no audience":          {with(map[string]any{"aud": nil}), webauth.ReasonWrongAudience},
		"wrong audience":       {with(map[string]any{"aud": "other"}), webauth.ReasonWrongAudience},
		"signed by another":    {signed(jose.RS256, webauthtest.NewKey(t)), webauth.ReasonInvalidSignature},
		"changed claims":       {strings.Split(good, ".")[0] + "." + part(issuer.Claims("account-2", now)) + "." + strings.Split(good, ".")[2], webauth.ReasonInvalidSignature},
		"RS512":                {signed(jose.RS512, issuer.Key), webauth.ReasonWrongAlgorithm},
		"HS256":                {signed(jose.HS256, public), webauth.ReasonWrongAlgorithm},
		"none":                 {part(map[string]string{"alg": "none", "kid": issuer.KeyID}) + "." + part(issuer.Claims("account-1", now)) + ".", webauth.ReasonWrongAlgorithm},
		"no key id":            {issuer.Sign(jose.RS256, issuer.Key, "", issuer.Claims("account-1", now)), webauth.ReasonUnknownKey},
		"no token":             {"nonsense", webauth.ReasonMalformed},
	} {
		account, err := v.Verify(tc.token)
		if reason(err) != tc.reason || (tc.reason == "") != (err == nil) {
			t.Errorf("%s: %v, want the reason %q", name, err, tc.reason)
		}
		if err == nil && account.Sub != "account-1" {
			t.Errorf("%s: sub %q", name, account.Sub)
		}
		if err != nil && strings.Contains(err.Error(), tc.token) {
			t.Errorf("%s: the error holds the token", name)
		}
	}
}

func TestRoles(t *testing.T) {
	issuer := webauthtest.New(t)
	c := &clock{now: time.Now()}
	v := verifier(t, issuer, c)
	for name, tc := range map[string]struct {
		claims map[string]any
		want   []string
	}{
		"none":        {nil, []string{}},
		"both":        {map[string]any{"realm_access": map[string]any{"roles": []string{"hand", "x", "boss"}}}, []string{"admin", "operator"}},
		"a whole key": {map[string]any{"realm_access.roles": []string{"hand"}}, []string{"operator"}},
		"not a list":  {map[string]any{"realm_access": "boss"}, []string{}},
	} {
		account, err := v.Verify(issuer.Token("a", c.Now(), tc.claims))
		if err != nil || !slices.Equal(account.Roles, tc.want) {
			t.Errorf("%s: %v %v, want %v", name, account.Roles, err, tc.want)
		}
	}
}

func TestTheKeysAreCachedAndReadAgain(t *testing.T) {
	issuer := webauthtest.New(t)
	c := &clock{now: time.Now()}
	v := verifier(t, issuer, c)
	verify := func(id string, key any) error {
		_, err := v.Verify(issuer.Sign(jose.RS256, key, id, issuer.Claims("a", c.Now())))
		return err
	}
	reads := func(want int) {
		t.Helper()
		if got := issuer.Reads(); got != want {
			t.Errorf("the keys were read %d times, want %d", got, want)
		}
	}
	for range 3 {
		if err := verify(issuer.KeyID, issuer.Key); err != nil {
			t.Fatal(err)
		}
	}
	reads(1)

	// Made-up ids: at most one read in 30 s.
	for _, id := range []string{"x", "y", "z"} {
		if err := verify(id, issuer.Key); reason(err) != webauth.ReasonUnknownKey {
			t.Errorf("unknown id: %v", err)
		}
	}
	reads(1)
	c.Advance(webauth.RetryAfter)
	for _, id := range []string{"x", "y", "z"} {
		_ = verify(id, issuer.Key)
	}
	reads(2)

	// A new key is found after the next read.
	second := webauthtest.NewKey(t)
	issuer.Publish("key-2", second)
	c.Advance(webauth.RetryAfter)
	if err := verify("key-2", second); err != nil {
		t.Fatal(err)
	}
	reads(3)

	// The provider is down: a cached key still works, an unknown id has no
	// verdict, also within the 30 s without a new read.
	issuer.SetDown(true)
	if err := verify(issuer.KeyID, issuer.Key); err != nil {
		t.Errorf("cached key: %v", err)
	}
	c.Advance(webauth.RetryAfter)
	for range 2 {
		if err := verify("x", issuer.Key); !errors.Is(err, webauth.ErrKeysUnavailable) {
			t.Errorf("unknown id while down: %v", err)
		}
	}
	reads(4)

	// Keys that are too old are not trusted while they cannot be read.
	c.Advance(webauth.MaxAge)
	if err := verify(issuer.KeyID, issuer.Key); !errors.Is(err, webauth.ErrKeysUnavailable) {
		t.Errorf("old keys while down: %v", err)
	}
	issuer.SetDown(false)
	c.Advance(webauth.RetryAfter)
	if err := verify(issuer.KeyID, issuer.Key); err != nil {
		t.Errorf("after the provider is back: %v", err)
	}
}

// The certificate of the keys is checked.
func TestTheKeysNeedATrustedCertificate(t *testing.T) {
	issuer := webauthtest.New(t)
	v, err := webauth.New(webauth.Options{Issuer: issuer.URL, Audience: webauthtest.Audience, KeysURL: issuer.KeysURL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Verify(issuer.Token("a", time.Now(), nil)); !errors.Is(err, webauth.ErrKeysUnavailable) {
		t.Errorf("an unknown certificate: %v", err)
	}
	if _, err := webauth.New(webauth.Options{Issuer: "i", Audience: "a", KeysURL: "http://keys"}); err == nil {
		t.Error("keys over HTTP are accepted")
	}
}
