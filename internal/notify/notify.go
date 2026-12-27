// Package notify sends the short messages of the dispatcher to the address the
// owner set (docs/configuration.md#notifications): an HTTPS POST of a little
// JSON, which ntfy, Gotify and own receivers take.
//
// The address can hold a secret. No error of this package repeats it, nor the
// errors of net/http, which name it.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The reason codes of a message.
const (
	ReasonHandover     = "handover"
	ReasonWorkerSilent = "worker_silent"
	ReasonWorkerBack   = "worker_back"
	// ReasonReleaseConflict is a conflict of a release pull request that no
	// session takes on any more, or whose solution partition does not merge; the
	// number is that of the pull request.
	ReasonReleaseConflict = "release_conflict"
	// ReasonMany stands for the cases there were too many of to send one by one.
	ReasonMany = "many"
	ReasonTest = "test"
	// ReasonRefinement is the collecting issue of a refine run; the number is
	// its own.
	ReasonRefinement = "refinement"
	// ReasonSecretScanning is new secret scanning alerts of a repository.
	ReasonSecretScanning = "secret_scanning"
	// ReasonIdle is an idle instance; the item is the one that holds up the
	// most.
	ReasonIdle = "idle"
	// ReasonBaseRed is a base that has been red for a while, ReasonBaseGreen
	// that it is green again. Neither has a number.
	ReasonBaseRed   = "base_red"
	ReasonBaseGreen = "base_green"
	// ReasonMergeTakenBack is a merge the dispatcher took back, the number is
	// that of its issue; ReasonRevertAsks a red base whose merge a person has
	// to take back or look at, the number is that of the pull request.
	ReasonMergeTakenBack = "merge_taken_back"
	ReasonRevertAsks     = "revert_asks"
)

// Timeout bounds one delivery.
const Timeout = 10 * time.Second

// Message is all that leaves the machine: no title, no finding and no text of
// a session.
type Message struct {
	// Text is the message in one line, made of the other fields.
	Text   string `json:"message"`
	Reason string `json:"reason"`
	Repo   string `json:"repo,omitempty"`
	Number int    `json:"number,omitempty"`
	URL    string `json:"url,omitempty"`
	// Count is the number of cases of a ReasonMany message.
	Count int `json:"count,omitempty"`
	// Questions is the number of open questions of a ReasonRefinement message.
	Questions *int `json:"questions,omitempty"`
}

// Item is the message about an item of a repository (owner/name).
func Item(reason, repo string, number int) Message {
	link := "https://github.com/" + repo + "/issues/" + strconv.Itoa(number)
	return Message{
		Text:   fmt.Sprintf("partition: %s %s#%d %s", reason, repo, number, link),
		Reason: reason, Repo: repo, Number: number, URL: link,
	}
}

// Refinement is the message about the collecting issue of a refine run.
func Refinement(repo string, number, questions int) Message {
	m := Item(ReasonRefinement, repo, number)
	m.Text += fmt.Sprintf(" questions %d", questions)
	m.Questions = &questions
	return m
}

// SecretScanning is the message about new secret scanning alerts of a
// repository. It says nothing of them: no number, type or place, only the
// link to the list, which GitHub shows to those who may see it.
func SecretScanning(repo string) Message {
	link := "https://github.com/" + repo + "/security/secret-scanning"
	return Message{
		Text:   fmt.Sprintf("partition: %s %s %s", ReasonSecretScanning, repo, link),
		Reason: ReasonSecretScanning, Repo: repo, URL: link,
	}
}

// Base is the message about the base branch of a repository that turned red or
// green again. It names no check, only the link to the branch.
func Base(reason, repo, branch string) Message {
	parts := strings.Split(branch, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	link := "https://github.com/" + repo + "/tree/" + strings.Join(parts, "/")
	return Message{
		Text:   fmt.Sprintf("partition: %s %s %s", reason, repo, link),
		Reason: reason, Repo: repo, URL: link,
	}
}

// Commits is the message about the commits of a repository, for a case that
// names no issue and no pull request.
func Commits(reason, repo string) Message {
	link := "https://github.com/" + repo + "/commits"
	return Message{Text: fmt.Sprintf("partition: %s %s %s", reason, repo, link), Reason: reason, Repo: repo, URL: link}
}

// Many is the message that stands for count cases.
func Many(count int) Message {
	return Message{Text: fmt.Sprintf("partition: %s %d", ReasonMany, count), Reason: ReasonMany, Count: count}
}

// Test is the message of partition notify test.
func Test() Message {
	return Message{Text: "partition: " + ReasonTest, Reason: ReasonTest}
}

// Client sends messages to one address.
type Client struct {
	address string
	http    http.Client
}

// CheckAddress refuses what is not an https address. The error does not
// repeat it.
func CheckAddress(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("notify: the address is not an https address")
	}
	return nil
}

// New returns a client for an https address; transport is nil for the default
// one.
func New(address string, transport http.RoundTripper) (*Client, error) {
	if err := CheckAddress(address); err != nil {
		return nil, err
	}
	return &Client{address: address, http: http.Client{
		Transport: transport,
		Timeout:   Timeout,
		// A redirect is not followed: the message goes to the address only.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// Send posts one message. Any answer but a 2xx is an error.
func (c *Client) Send(ctx context.Context, m Message) error {
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.address, bytes.NewReader(body))
	if err != nil {
		return errors.New("notify: the request cannot be made")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "partition")
	res, err := c.http.Do(req)
	if err != nil {
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			return errors.New("notify: the receiver did not answer in time")
		}
		return errors.New("notify: the receiver cannot be reached over HTTPS")
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("notify: the receiver answered %d", res.StatusCode)
	}
	return nil
}
