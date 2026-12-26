// Package signin is the sign-in of a person at the command line (ADR 0007): the
// device flow of OAuth 2 (RFC 8628) at the identity provider the web listener
// names, the file that keeps the refresh token, and the access tokens made from
// it. Access tokens stay in memory. No error holds a token or a code of the
// device flow that would let another sign in.
package signin

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	// scope asks for a refresh token that outlives the session of the browser.
	scope          = "openid offline_access"
	deviceGrant    = "urn:ietf:params:oauth:grant-type:device_code"
	maxAnswerBytes = 1 << 20
	requestTimeout = 30 * time.Second
	// early is how long before its end an access token is renewed.
	early = 30 * time.Second
)

var (
	// ErrNotSignedIn: there is no file of a sign-in.
	ErrNotSignedIn = errors.New("nobody is signed in; run partition login")
	// ErrEnded: the provider takes the refresh token no more.
	ErrEnded = errors.New("the sign-in has ended at the identity provider; run partition login again")
)

// stored is the content of the file of a sign-in.
type stored struct {
	// Web is the address of the web listener, CAFile the certificates that
	// verify it and the provider beside those of the system.
	Web    string `json:"web"`
	CAFile string `json:"ca_file,omitempty"`
	// The client and the addresses of the provider.
	ClientID      string `json:"client_id"`
	TokenURL      string `json:"token_url"`
	EndSessionURL string `json:"end_session_url,omitempty"`
	RevocationURL string `json:"revocation_url,omitempty"`
	RefreshToken  string `json:"refresh_token"`
}

// DefaultFile is where a sign-in is kept without another place.
func DefaultFile() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", errors.New("there is no configuration directory of the person; give --login-file")
	}
	return filepath.Join(dir, "partition", "login.json"), nil
}

// client trusts the roots of the system and those of caFile. It follows no
// redirect, which would carry a token somewhere else.
func client(caFile string) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		data, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("the CA file cannot be read: %w", err)
		}
		roots, err := x509.SystemCertPool()
		if err != nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(data) {
			return nil, errors.New("the CA file holds no certificate in PEM")
		}
		transport.TLSClientConfig.RootCAs = roots
	}
	return &http.Client{
		Transport:     transport,
		Timeout:       requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

func isHTTPS(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

// printable keeps what a provider says to one short printable line.
func printable(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	if runes := []rune(text); len(runes) > 300 {
		return string(runes[:300]) + "…"
	}
	return text
}

// reply is an answer of the provider or of the web listener.
type reply struct {
	status int
	body   []byte
}

// errorCode is the "error" of a refusal of OAuth 2.
func (r reply) errorCode() string {
	var e struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(r.body, &e)
	return printable(e.Error)
}

func send(ctx context.Context, c *http.Client, method, address string, form url.Values, bearer string) (reply, error) {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return reply{}, errors.New("the address is not valid")
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := c.Do(req)
	if err != nil {
		return reply{}, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxAnswerBytes))
	return reply{res.StatusCode, data}, err
}

// getJSON reads a public document.
func getJSON(ctx context.Context, c *http.Client, address string, into any) error {
	r, err := send(ctx, c, http.MethodGet, address, nil, "")
	if err != nil {
		return fmt.Errorf("cannot read %s (is it running, and is --ca-file the CA of partition?): %w", address, err)
	}
	if r.status != http.StatusOK {
		return fmt.Errorf("%s answered %d", address, r.status)
	}
	if err := json.Unmarshal(r.body, into); err != nil {
		return fmt.Errorf("the answer of %s cannot be read: %w", address, err)
	}
	return nil
}

type tokens struct {
	Access    string `json:"access_token"`
	Refresh   string `json:"refresh_token"`
	ExpiresIn int    `json:"expires_in"`
}

// LoginOptions make a sign-in.
type LoginOptions struct {
	// Web is the https address of the web listener, CAFile the certificates of
	// partition and File where the sign-in is kept.
	Web, CAFile, File string
	// Out takes what the person has to read.
	Out io.Writer
	// Wait waits between two polls; nil waits that long.
	Wait func(context.Context, time.Duration) error
}

func wait(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// Login signs a person in with the device flow and stores the refresh token.
func Login(ctx context.Context, opts LoginOptions) error {
	if opts.Wait == nil {
		opts.Wait = wait
	}
	web := strings.TrimSuffix(opts.Web, "/")
	if !isHTTPS(web) {
		return errors.New("--web is not an https address without a user")
	}
	if opts.CAFile != "" {
		absolute, err := filepath.Abs(opts.CAFile)
		if err != nil {
			return err
		}
		opts.CAFile = absolute
	}
	c, err := client(opts.CAFile)
	if err != nil {
		return err
	}
	// A file that is there and open to others is refused before anyone signs
	// in.
	if _, err := read(opts.File); err != nil && !errors.Is(err, ErrNotSignedIn) {
		return err
	}

	var config struct {
		Issuer   string `json:"issuer"`
		ClientID string `json:"cli_client_id"`
	}
	if err := getJSON(ctx, c, web+"/config.json", &config); err != nil {
		return err
	}
	if config.ClientID == "" {
		return errors.New("the dispatcher names no client for the command line: set web.cli_client_id " +
			"in partition.yaml on server and start the dispatcher again (docs/watching.md)")
	}
	if !isHTTPS(config.Issuer) {
		return errors.New("the issuer the dispatcher names is not an https address")
	}
	var provider struct {
		Issuer     string `json:"issuer"`
		Device     string `json:"device_authorization_endpoint"`
		Token      string `json:"token_endpoint"`
		EndSession string `json:"end_session_endpoint"`
		Revocation string `json:"revocation_endpoint"`
	}
	if err := getJSON(ctx, c, strings.TrimSuffix(config.Issuer, "/")+"/.well-known/openid-configuration", &provider); err != nil {
		return err
	}
	switch {
	case provider.Issuer != config.Issuer:
		return errors.New("the identity provider names another issuer than the dispatcher")
	case !isHTTPS(provider.Device) || !isHTTPS(provider.Token):
		return errors.New("the identity provider has no device flow")
	}

	r, err := send(ctx, c, http.MethodPost, provider.Device,
		url.Values{"client_id": {config.ClientID}, "scope": {scope}}, "")
	if err != nil {
		return fmt.Errorf("cannot reach the identity provider: %w", err)
	}
	if r.status != http.StatusOK {
		switch code := r.errorCode(); code {
		case "invalid_client", "unauthorized_client":
			return fmt.Errorf("the identity provider has no client %q that may use the device flow (%s): "+
				"add it as docs/watching.md says; the web app is not affected", printable(config.ClientID), code)
		default:
			return fmt.Errorf("the identity provider refused to start the sign-in (%d %s)", r.status, code)
		}
	}
	var device struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		Address    string `json:"verification_uri"`
		Complete   string `json:"verification_uri_complete"`
		ExpiresIn  int    `json:"expires_in"`
		Interval   int    `json:"interval"`
	}
	if err := json.Unmarshal(r.body, &device); err != nil || device.DeviceCode == "" || !isHTTPS(device.Address) {
		return errors.New("the answer of the identity provider to the start of the sign-in cannot be read")
	}
	fmt.Fprintf(opts.Out, "Open %s and enter the code %s\n", printable(device.Address), printable(device.UserCode))
	if isHTTPS(device.Complete) {
		fmt.Fprintf(opts.Out, "or open %s\n", printable(device.Complete))
	}

	got, err := poll(ctx, c, opts.Wait, provider.Token, config.ClientID, device.DeviceCode,
		time.Duration(device.Interval)*time.Second, time.Duration(device.ExpiresIn)*time.Second)
	if err != nil {
		return err
	}
	if got.Refresh == "" || got.Access == "" {
		return errors.New("the identity provider gave no refresh token: let the client have the scope offline_access")
	}
	unlock, err := lock(opts.File)
	if err != nil {
		return err
	}
	defer unlock()
	err = write(opts.File, stored{Web: web, CAFile: opts.CAFile, ClientID: config.ClientID, TokenURL: provider.Token,
		EndSessionURL: provider.EndSession, RevocationURL: provider.Revocation, RefreshToken: got.Refresh})
	if err != nil {
		return err
	}
	report(ctx, c, web, got.Access, opts.Out)
	return nil
}

// poll asks for the tokens until the person has signed in.
func poll(ctx context.Context, c *http.Client, waitFor func(context.Context, time.Duration) error,
	address, clientID, code string, interval, lifetime time.Duration) (tokens, error) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if lifetime <= 0 {
		lifetime = 10 * time.Minute
	}
	const expired = "the code expired before the sign-in; run partition login again"
	// The waits are counted, so a provider cannot make the command wait for
	// ever.
	for waited := time.Duration(0); waited < lifetime; {
		if err := waitFor(ctx, interval); err != nil {
			return tokens{}, err
		}
		waited += interval
		r, err := send(ctx, c, http.MethodPost, address,
			url.Values{"grant_type": {deviceGrant}, "client_id": {clientID}, "device_code": {code}}, "")
		if err != nil {
			return tokens{}, fmt.Errorf("cannot reach the identity provider; run partition login again: %w", err)
		}
		if r.status == http.StatusOK {
			var got tokens
			if err := json.Unmarshal(r.body, &got); err != nil {
				return tokens{}, errors.New("the tokens of the identity provider cannot be read")
			}
			return got, nil
		}
		switch refused := r.errorCode(); refused {
		case "authorization_pending":
		case "slow_down":
			interval += 5 * time.Second
		case "access_denied":
			return tokens{}, errors.New("the sign-in was refused at the identity provider; run partition login again and allow it")
		case "expired_token":
			return tokens{}, errors.New(expired)
		default:
			return tokens{}, fmt.Errorf("the identity provider refused the sign-in (%d %s); run partition login again",
				r.status, refused)
		}
	}
	return tokens{}, errors.New(expired)
}

// report says who is signed in, as far as the web listener tells.
func report(ctx context.Context, c *http.Client, web, access string, out io.Writer) {
	var me struct {
		User  string   `json:"user"`
		Roles []string `json:"roles"`
		Sub   string   `json:"sub"`
	}
	r, err := send(ctx, c, http.MethodGet, web+"/v1/me", nil, access)
	if err == nil {
		err = json.Unmarshal(r.body, &me)
	}
	switch {
	case err == nil && r.status == http.StatusOK:
		roles := "none"
		if len(me.Roles) > 0 {
			roles = printable(strings.Join(me.Roles, ", "))
		}
		fmt.Fprintf(out, "Signed in as %s, roles: %s.\n", printable(me.User), roles)
	case err == nil && r.status == http.StatusForbidden && me.Sub != "":
		fmt.Fprintf(out, "Signed in, but the account is linked to no user: run partition user link <user> %s on server.\n",
			printable(me.Sub))
	default:
		fmt.Fprintln(out, "Signed in. The dispatcher could not be asked who that is.")
	}
}

// Logout ends the session at the provider and removes the file.
func Logout(ctx context.Context, file string) error {
	if _, err := read(file); err != nil {
		return err
	}
	unlock, err := lock(file)
	if err != nil {
		return err
	}
	defer unlock()
	kept, err := read(file)
	if err != nil {
		return err
	}
	c, err := client(kept.CAFile)
	if err != nil {
		return err
	}
	// ended posts to an address of the provider; a token that has ended
	// already is as good as ended now.
	ended := func(address string, form url.Values) error {
		r, err := send(ctx, c, http.MethodPost, address, form, "")
		switch {
		case err != nil:
			return fmt.Errorf("cannot reach the identity provider: %w", err)
		case r.status/100 == 2 || r.errorCode() == "invalid_grant":
			return nil
		}
		return fmt.Errorf("the identity provider answered %d %s", r.status, r.errorCode())
	}
	failed := errors.New("the identity provider has no address to end a session")
	if kept.EndSessionURL != "" && isHTTPS(kept.EndSessionURL) {
		failed = ended(kept.EndSessionURL, url.Values{"client_id": {kept.ClientID}, "refresh_token": {kept.RefreshToken}})
	}
	// Where the provider revokes tokens (RFC 7009), that decides.
	if kept.RevocationURL != "" && isHTTPS(kept.RevocationURL) {
		failed = ended(kept.RevocationURL, url.Values{"client_id": {kept.ClientID},
			"token": {kept.RefreshToken}, "token_type_hint": {"refresh_token"}})
	}
	if failed != nil {
		return fmt.Errorf("the session is not ended and %s is kept; run partition logout again: %w", file, failed)
	}
	return os.Remove(file)
}

// read reads the file of a sign-in, which must have mode 0600.
func read(file string) (stored, error) {
	info, err := os.Stat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return stored{}, ErrNotSignedIn
	}
	if err != nil {
		return stored{}, fmt.Errorf("the file of the sign-in: %w", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		return stored{}, fmt.Errorf("the file of the sign-in %s has mode %04o, it must have 0600", file, mode)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return stored{}, fmt.Errorf("the file of the sign-in: %w", err)
	}
	var s stored
	// The error of the decoder could quote the token.
	if json.Unmarshal(data, &s) != nil || s.RefreshToken == "" || !isHTTPS(s.Web) || !isHTTPS(s.TokenURL) {
		return stored{}, fmt.Errorf("the file of the sign-in %s cannot be read; remove it and run partition login", file)
	}
	return s, nil
}

// write replaces the file as a whole, so that the refresh token before is
// there until the new one is.
func write(file string, s stored) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	// CreateTemp makes the file with mode 0600.
	temp, err := os.CreateTemp(filepath.Dir(file), ".login-*")
	if err == nil {
		defer os.Remove(temp.Name())
		_, err = temp.Write(data)
		err = errors.Join(err, temp.Chmod(0o600), temp.Sync(), temp.Close())
	}
	if err == nil {
		err = os.Rename(temp.Name(), file)
	}
	if err != nil {
		return fmt.Errorf("the sign-in cannot be stored: %w", err)
	}
	return nil
}

// lock holds the file of a sign-in for one process, so that of two that renew
// at once the second takes the token the first stored.
func lock(file string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, fmt.Errorf("the sign-in cannot be stored: %w", err)
	}
	f, err := os.OpenFile(file+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("the sign-in cannot be locked: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, fmt.Errorf("the sign-in cannot be locked: %w", err)
	}
	return func() { f.Close() }, nil
}
