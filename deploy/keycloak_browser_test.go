package deploy

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// person is an account of the realm and what it has: a password and, once set
// up, the secret of its one-time password.
type person struct {
	username, password string
	// otp is the secret, counter the time step of the last code, since Keycloak
	// takes no code twice.
	otp     string
	counter int64
	// stops: the person has no second factor at hand and gives up where one is
	// asked for. wrong: they enter a code that does not fit.
	stops, wrong bool
}

// code is the one-time password of RFC 6238 as the realm has it: SHA-1, six
// digits, 30 seconds. It waits for a step the realm has not seen.
func (p *person) code() string {
	step := max(time.Now().Unix()/30, p.counter+1)
	// The realm takes the step before and after its own.
	for step > time.Now().Unix()/30+1 {
		time.Sleep(time.Second)
	}
	p.counter = step
	mac := hmac.New(sha1.New, []byte(p.otp))
	_ = binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	value := binary.BigEndian.Uint32(sum[sum[len(sum)-1]&0xf:]) & 0x7fffffff
	return fmt.Sprintf("%06d", value%1_000_000)
}

var (
	loginForm   = formWith(`id="kc-form-login"`)
	setupForm   = formWith(`id="kc-totp-settings-form"`)
	otpForm     = formWith(`id="kc-otp-login-form"`)
	consentForm = formWith(`action="[^"]*/login-actions/consent`)
	hiddenField = regexp.MustCompile(`type="hidden"[^>]*name="([^"]+)"[^>]*value="([^"]*)"`)
	formAction  = regexp.MustCompile(`action="([^"]+)"`)
	setupSecret = regexp.MustCompile(`name="totpSecret"[^>]*value="([^"]+)"`)
)

// formWith matches the opening tag of the form with that attribute.
func formWith(attribute string) *regexp.Regexp {
	return regexp.MustCompile(`(?s)<form[^>]*` + attribute + `[^>]*>`)
}

// browser keeps the cookies of one sign-in. code is what reached the redirect
// address of the web app.
type browser struct {
	t      *testing.T
	client *http.Client
	code   string
	// at is the address of the last page, against which a form of it posts.
	at *url.URL
}

// newBrowser is a new browser. With plainCookies as the jar it sends Secure
// cookies over the HTTP of the stand-in.
func newBrowser(t *testing.T, jar http.CookieJar, web string) *browser {
	t.Helper()
	own, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, plain := jar.(plainCookies); plain {
		jar = plainCookies{own}
	} else {
		jar = own
	}
	b := &browser{t: t}
	b.client = &http.Client{Jar: jar, Timeout: 30 * time.Second,
		CheckRedirect: func(r *http.Request, _ []*http.Request) error {
			if web != "" && strings.HasPrefix(r.URL.String(), web) {
				b.code = r.URL.Query().Get("code")
				return http.ErrUseLastResponse
			}
			return nil
		}}
	return b
}

func (b *browser) read(response *http.Response, err error) string {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	b.at = response.Request.URL
	body, err := io.ReadAll(response.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	return string(body)
}

func (b *browser) open(address string) string {
	b.t.Helper()
	return b.read(b.client.Get(address))
}

func (b *browser) post(address string, form url.Values) string {
	b.t.Helper()
	return b.read(b.client.PostForm(address, form))
}

// walk fills in the pages of a sign-in until one is none of them, and names
// what was asked for: "password", "otp setup", "otp" and "consent". Each is
// answered once, so a page that comes back ends the walk.
func (b *browser) walk(page string, who *person) (string, []string) {
	b.t.Helper()
	var asked []string
	done := map[string]bool{}
	for {
		var step string
		var tag []string
		var answer url.Values
		switch {
		case loginForm.MatchString(page):
			step, tag = "password", loginForm.FindStringSubmatch(page)
			answer = url.Values{"username": {who.username}, "password": {who.password}}
		case setupForm.MatchString(page):
			step, tag = "otp setup", setupForm.FindStringSubmatch(page)
		case otpForm.MatchString(page):
			step, tag = "otp", otpForm.FindStringSubmatch(page)
		case consentForm.MatchString(page):
			step, tag = "consent", consentForm.FindStringSubmatch(page)
			// The page names the request it asks about in a hidden field.
			answer = url.Values{"accept": {"Yes"}}
			for _, field := range hiddenField.FindAllStringSubmatch(page, -1) {
				answer.Set(field[1], html.UnescapeString(field[2]))
			}
		default:
			return page, asked
		}
		if done[step] {
			return page, asked
		}
		done[step] = true
		asked = append(asked, step)
		if who.stops && step != "password" {
			return page, asked
		}
		switch step {
		case "otp setup":
			secret := setupSecret.FindStringSubmatch(page)
			if secret == nil {
				b.t.Fatalf("no secret on the page:\n%s", page)
			}
			who.otp = html.UnescapeString(secret[1])
			answer = url.Values{"totpSecret": {who.otp}, "totp": {who.code()}, "userLabel": {"test"}}
		case "otp":
			code := who.code()
			if who.wrong {
				// The first digit one higher than the right one.
				code = string('0'+(code[0]-'0'+1)%10) + code[1:]
			}
			answer = url.Values{"otp": {code}}
		}
		action := formAction.FindStringSubmatch(tag[0])
		if action == nil {
			b.t.Fatalf("a form without an address:\n%s", page)
		}
		address, err := b.at.Parse(html.UnescapeString(action[1]))
		if err != nil {
			b.t.Fatal(err)
		}
		page = b.post(address.String(), answer)
	}
}
