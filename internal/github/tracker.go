package github

// The tracker questions: whether an item is accepted (the ready mark of ADR
// 0022 of GravionLabs/skills, as planner/scripts/ready-mark.mts verifies it),
// what holds it back and which tags it requires. The text of an issue is data.
// Its only writes are the handover of an item, the close of a merged one, the
// comment of a report (report.go) and, where a tracker has one, the status. The ready mark is written by a person
// only (ready.go).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/store"
)

const (
	needsLabel = "needs:"
	// HandoverLabel marks an item the dispatcher handed to a person.
	HandoverLabel = "agent:handover"
)

type label struct {
	Name string `json:"name"`
}

type issue struct {
	// ID is the database id, by which a blocker is named in a write.
	ID            int64      `json:"id"`
	Number        int        `json:"number"`
	Title         string     `json:"title"`
	Body          string     `json:"body"`
	State         string     `json:"state"`
	StateReason   string     `json:"state_reason"`
	ClosedAt      *time.Time `json:"closed_at"`
	UpdatedAt     *time.Time `json:"updated_at"`
	CreatedAt     time.Time  `json:"created_at"`
	Labels        []label    `json:"labels"`
	RepositoryURL string     `json:"repository_url"`
	PullRequest   *struct{}  `json:"pull_request"`
	// ParentURL and SubIssues tell whether the issue has a parent, see
	// namesNoParent.
	ParentURL string    `json:"parent_issue_url"`
	SubIssues *struct{} `json:"sub_issues_summary"`
	// Dependencies is nil when GitHub names none, as for a pull request.
	Dependencies *struct {
		Blocking int `json:"blocking"`
	} `json:"issue_dependencies_summary"`
	Milestone *struct {
		Title string `json:"title"`
	} `json:"milestone"`
}

func (i issue) repo() string {
	_, repo, _ := strings.Cut(i.RepositoryURL, "/repos/")
	return repo
}

func (i issue) hasLabel(name string) bool {
	return slices.ContainsFunc(i.Labels, func(l label) bool { return strings.EqualFold(l.Name, name) })
}

// requiredTags are the tags of the needs:<tag> labels.
func (i issue) requiredTags() []string {
	var tags []string
	for _, l := range i.Labels {
		if tag, ok := strings.CutPrefix(l.Name, needsLabel); ok && tag != "" {
			tags = append(tags, tag)
		}
	}
	slices.Sort(tags)
	return tags
}

// labelNames are the names of all labels of the issue, in their order.
func (i issue) labelNames() []string {
	names := make([]string, 0, len(i.Labels))
	for _, l := range i.Labels {
		names = append(names, l.Name)
	}
	return names
}

func (i issue) isKind(kind string) bool {
	return strings.HasPrefix(strings.ToLower(i.Title), "["+kind+"]") || i.hasLabel(kind)
}

// completed: closed as not planned or as a duplicate shipped nothing.
func (i issue) completed() bool {
	return i.State == "closed" && i.StateReason != "not_planned" && i.StateReason != "duplicate"
}

// bodyHash is the SHA-256 of the body with LF line endings.
func bodyHash(body string) string {
	sum := sha256.Sum256([]byte(strings.ReplaceAll(body, "\r\n", "\n")))
	return hex.EncodeToString(sum[:])
}

var (
	marker  = regexp.MustCompile(`^<!-- ready: sha256=([0-9a-f]{64}) -->`)
	trusted = []string{"OWNER", "MEMBER", "COLLABORATOR"}
)

// comment is a comment of an issue, as far as the ready mark needs it.
type comment struct {
	ID          int64     `json:"id"`
	Body        string    `json:"body"`
	Association string    `json:"author_association"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	User        *struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"user"`
	// App is the GitHub App a comment was written through.
	App *struct {
		ID       int64  `json:"id"`
		ClientID string `json:"client_id"`
	} `json:"performed_via_github_app"`
}

// releases says whether the log holds the release of the text with the hash of
// the issue in hand; nil knows of none.
type releases func(bodySHA256 string) (bool, error)

func (c *Client) comments(ctx context.Context, repo string, number int) ([]comment, error) {
	return list[comment](ctx, c, repo, "/issues/{n}/comments",
		"/issues/"+strconv.Itoa(number)+"/comments?per_page=100")
}

// countingMark returns the index of the ready marker that counts, or -1: the
// last one of an author with write access, or of the app of the client with a
// release of its hash.
func (c *Client) countingMark(ctx context.Context, repo string, comments []comment, released releases) (int, error) {
	for i, co := range slices.Backward(comments) {
		if !marker.MatchString(co.Body) || co.User == nil || co.User.Login == "" {
			continue
		}
		// The mark of an app is never that of a person.
		if co.User.Type == "Bot" {
			if released == nil || !c.ownMark(co) {
				continue
			}
			ok, err := released(markedHash(co.Body))
			if err != nil {
				return -1, err
			}
			if ok {
				return i, nil
			}
			continue
		}
		ok, err := c.writeAccess(ctx, repo, co)
		if err != nil {
			return -1, err
		}
		if ok {
			return i, nil
		}
	}
	return -1, nil
}

// writeAccess reports whether the author of a comment, who has a login, may
// write to the repository: by the association and then the permission.
func (c *Client) writeAccess(ctx context.Context, repo string, co comment) (bool, error) {
	if !slices.Contains(trusted, co.Association) {
		return false, nil
	}
	var answer struct {
		Permission string `json:"permission"`
	}
	err := c.get(ctx, repo, "/collaborators/{login}/permission",
		"/collaborators/"+url.PathEscape(co.User.Login)+"/permission", &answer)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return answer.Permission == "write" || answer.Permission == "admin", nil
}

// markedHash is the hash of a marker comment, empty for any other comment.
func markedHash(body string) string {
	if match := marker.FindStringSubmatch(body); match != nil {
		return match[1]
	}
	return ""
}

// mark returns the hash of the ready marker that counts, empty without one. A
// failed read is an error, never "no mark": a withdrawal cannot be taken back.
func (c *Client) mark(ctx context.Context, repo string, number int, released releases) (string, error) {
	comments, err := c.comments(ctx, repo, number)
	if err != nil {
		return "", err
	}
	i, err := c.countingMark(ctx, repo, comments, released)
	if err != nil || i < 0 {
		return "", err
	}
	return markedHash(comments[i].Body), nil
}

// markHolds reports whether the ready marker that counts holds the hash.
func (c *Client) markHolds(ctx context.Context, repo string, number int, hash string, released releases) (bool, error) {
	marked, err := c.mark(ctx, repo, number, released)
	return err == nil && marked != "" && marked == hash, err
}

func (c *Client) issue(ctx context.Context, repo string, number int) (issue, error) {
	var i issue
	err := c.get(ctx, repo, "/issues/{n}", "/issues/"+strconv.Itoa(number), &i)
	return i, err
}

// IssueText returns the title and body of an issue.
func (c *Client) IssueText(ctx context.Context, repo string, number int) (title, body string, err error) {
	i, err := c.issue(ctx, repo, number)
	return i.Title, i.Body, err
}

// openBlockers returns the open issues of the blocked-by links of the item.
func (c *Client) openBlockers(ctx context.Context, repo string, number int) ([]issue, error) {
	blockers, err := list[issue](ctx, c, repo, "/issues/{n}/dependencies/blocked_by",
		"/issues/"+strconv.Itoa(number)+"/dependencies/blocked_by?per_page=100")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(blockers, func(b issue) bool { return b.State != "open" }), nil
}

// maxWaitingReads bounds the reads that count what waits for one item.
const maxWaitingReads = 20

// blocksNone reports whether GitHub says that no open issue waits for this one.
func (i issue) blocksNone() bool { return i.Dependencies != nil && i.Dependencies.Blocking == 0 }

// waiting counts the open issues of the repository that wait for the item,
// directly or through others, each once. An issue that names how many it blocks
// is not asked when it blocks none, so most items cost no read. After
// maxWaitingReads, or with an error, the count is what was seen until then.
func (c *Client) waiting(ctx context.Context, repo string, item issue) (int, error) {
	seen := map[int]bool{item.Number: true}
	next := []issue{item}
	for reads := 0; len(next) > 0 && reads < maxWaitingReads; {
		i := next[0]
		next = next[1:]
		if i.blocksNone() {
			continue
		}
		reads++
		blocked, err := list[issue](ctx, c, repo, "/issues/{n}/dependencies/blocking",
			"/issues/"+strconv.Itoa(i.Number)+"/dependencies/blocking?per_page=100")
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return len(seen) - 1, err
		}
		for _, b := range blocked {
			if b.State != "open" || seen[b.Number] || (b.repo() != "" && !strings.EqualFold(b.repo(), repo)) {
				continue
			}
			seen[b.Number] = true
			next = append(next, b)
		}
	}
	return len(seen) - 1, nil
}

// The Requires: lines, as deliver/scripts/loop/requires.mts reads them.
var (
	examples     = regexp.MustCompile("(?m)<!--[\\s\\S]*?-->|^[ \t]*```[\\s\\S]*?^[ \t]*```")
	requiresLine = regexp.MustCompile(`(?m)^[ \t]*(?:[-*][ \t]+)?Requires:(.*)$`)
	requirementR = regexp.MustCompile(`^([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)(?:@(M\d+(?:\.\d+)*)[ \t]+(?:released|rc)|#([1-9]\d*))$`)
	milestoneR   = regexp.MustCompile(`(?i)^M(\d+(?:\.\d+)*)(?:\s|$)`)
	versionR     = regexp.MustCompile(`\((v?\d+\.\d+\.\d+[^()\s]*)\)\s*$`)
	releaseTagR  = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)
)

// The Cost limit: line bounds what the report of an issue may cost. It is read
// like Requires:, outside code fences and HTML comments.
var (
	costLine = regexp.MustCompile(`(?m)^[ \t]*(?:[-*][ \t]+)?Cost limit:(.*)$`)
	costR    = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)[ \t]+USD$`)
)

// parseCostLimit returns the amount of the Cost limit: line, zero without one,
// with a line that is not `<amount> USD` with an amount above zero, and with
// lines that name different amounts.
func parseCostLimit(body string) float64 {
	limit := 0.0
	for _, line := range costLine.FindAllStringSubmatch(examples.ReplaceAllString(body, ""), -1) {
		m := costR.FindStringSubmatch(strings.TrimSpace(strings.ReplaceAll(line[1], "`", "")))
		if m == nil {
			return 0
		}
		amount, err := strconv.ParseFloat(m[1], 64)
		if err != nil || amount <= 0 || (limit != 0 && amount != limit) {
			return 0
		}
		limit = amount
	}
	return limit
}

// The Touches: line names the files an issue plans to change. It is read like
// Requires:, outside code fences and HTML comments.
var (
	touchesLine = regexp.MustCompile(`(?m)^[ \t]*(?:[-*][ \t]+)?Touches:(.*)$`)
	// bracketed is a remark after a path, such as (new). A bracket with no
	// space before it belongs to the path, as in app/[id]/page.tsx.
	bracketed = regexp.MustCompile(`(^|[ \t])(\([^()]*(\)|$)|\[[^\[\]]*(\]|$))`)
)

// parseTouches returns the paths of the Touches: lines, separated by commas,
// each once and without a leading ./ or backticks. What has a space in it is
// text and no path.
func parseTouches(body string) []string {
	var out []string
	for _, line := range touchesLine.FindAllStringSubmatch(examples.ReplaceAllString(body, ""), -1) {
		text := bracketed.ReplaceAllString(strings.ReplaceAll(line[1], "`", ""), "$1")
		for _, path := range strings.Split(text, ",") {
			path = strings.TrimSpace(path)
			for strings.HasPrefix(path, "./") {
				path = strings.TrimPrefix(path, "./")
			}
			if path == "" || strings.ContainsAny(path, " \t") || slices.Contains(out, path) {
				continue
			}
			out = append(out, path)
		}
	}
	return out
}

// The Caused by: line of a bug issue names the issue that brought the fault in.
// It is read like Requires:, outside code fences and HTML comments.
var (
	causedLine = regexp.MustCompile(`(?m)^[ \t]*(?:[-*][ \t]+)?Caused by:(.*)$`)
	causeR     = regexp.MustCompile(`^#([1-9]\d*)$`)
)

// parseCausedBy returns the numbers of the Caused by: lines, each once. A line
// that names anything but one #<n> is dropped.
func parseCausedBy(body string) []int {
	var out []int
	for _, line := range causedLine.FindAllStringSubmatch(examples.ReplaceAllString(body, ""), -1) {
		m := causeR.FindStringSubmatch(strings.TrimSpace(strings.ReplaceAll(line[1], "`", "")))
		if m == nil {
			continue
		}
		if n, err := strconv.Atoi(m[1]); err == nil && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// requirement names a closed milestone or a released Feature of a repository.
type requirement struct {
	repo      string
	milestone string
	feature   int
	// by is the issue whose line names it, see requirementsOf.
	by string
}

// named is a requirement with the hash of the body that names it.
type named struct {
	requirement
	body string
}

// requirementsOf are the requirements the body of an issue names.
func requirementsOf(repo string, i issue) []named {
	by, body := strings.ToLower(repo)+"#"+strconv.Itoa(i.Number), bodyHash(i.Body)
	var out []named
	for _, r := range parseRequires(i.Body) {
		r.by = by
		out = append(out, named{requirement: r, body: body})
	}
	return out
}

// parseRequires drops a line that is neither form or names no repository.
func parseRequires(body string) []requirement {
	var out []requirement
	for _, line := range requiresLine.FindAllStringSubmatch(examples.ReplaceAllString(body, ""), -1) {
		m := requirementR.FindStringSubmatch(strings.TrimSpace(strings.ReplaceAll(line[1], "`", "")))
		if m == nil || m[1] == "." || m[1] == ".." || m[2] == "." || m[2] == ".." {
			continue
		}
		r := requirement{repo: m[1] + "/" + m[2], milestone: m[3]}
		if m[4] != "" {
			n, err := strconv.Atoi(m[4])
			if err != nil {
				continue
			}
			r.feature = n
		}
		out = append(out, r)
	}
	return out
}

// milestoneKey makes M013, M13 Topic (1.2.0) and M013 (1.2.0) the same.
func milestoneKey(title string) string {
	m := milestoneR.FindStringSubmatch(title)
	if m == nil {
		return ""
	}
	parts := strings.Split(m[1], ".")
	for i, p := range parts {
		if parts[i] = strings.TrimLeft(p, "0"); parts[i] == "" {
			parts[i] = "0"
		}
	}
	return strings.Join(parts, ".")
}

// namesNoParent reports whether GitHub says that the issue has no parent: it
// sends the sub-issue figures and no parent_issue_url.
func (i issue) namesNoParent() bool { return i.SubIssues != nil && i.ParentURL == "" }

// requiresMet checks the Requires: lines of the item and of its Feature.
func (c *Client) requiresMet(ctx context.Context, repo string, i issue) (bool, error) {
	return c.requires(ctx, repo, i, c.askMet)
}

func (c *Client) requires(ctx context.Context, repo string, i issue, met requirementCheck) (bool, error) {
	requirements := requirementsOf(repo, i)
	var parent issue
	err := c.get(ctx, repo, "/issues/{n}/parent", "/issues/"+strconv.Itoa(i.Number)+"/parent", &parent)
	switch {
	case errors.Is(err, ErrNotFound):
	case err != nil:
		return false, err
	case parent.isKind("feature"):
		of := parent.repo()
		if of == "" {
			of = repo
		}
		requirements = append(requirements, requirementsOf(of, parent)...)
	}
	return allMet(ctx, requirements, met)
}

// requiresMetBlocked is requiresMet for an issue that a blocker holds back.
// It is asked at every read, so it does not ask for a parent GitHub does not
// name: that answer is a 404, which has no ETag and counts against the quota
// each time. For the same reason it remembers what a requirement names in vain
// and whether a completed Feature is released, see rememberedMet and
// rememberedRelease. Acceptance still asks.
func (c *Client) requiresMetBlocked(ctx context.Context, repo string, i issue) (bool, error) {
	if i.namesNoParent() {
		return allMet(ctx, requirementsOf(repo, i), c.rememberedMet)
	}
	return c.requires(ctx, repo, i, c.rememberedMet)
}

// requirementCheck reports whether a requirement is met.
type requirementCheck func(context.Context, named) (bool, error)

// allMet: what a requirement names and GitHub does not find is not met.
func allMet(ctx context.Context, requirements []named, check requirementCheck) (bool, error) {
	for _, r := range requirements {
		met, err := check(ctx, r)
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		if err != nil || !met {
			return false, err
		}
	}
	return true, nil
}

func (c *Client) askMet(ctx context.Context, r named) (bool, error) {
	return c.met(ctx, r.requirement, c.askRelease)
}

// rememberedMet is askMet for a blocked issue. A 404 has no ETag, so what was
// not found is asked again only when the body that names it changed, or after
// a restart.
func (c *Client) rememberedMet(ctx context.Context, r named) (bool, error) {
	c.mu.Lock()
	body, missing := c.missing[r.requirement]
	c.mu.Unlock()
	if missing && body == r.body {
		return false, nil
	}
	met, err := c.met(ctx, r.requirement, c.rememberedRelease)
	if errors.Is(err, ErrNotFound) {
		c.mu.Lock()
		c.missing[r.requirement] = r.body
		c.mu.Unlock()
	}
	return met, err
}

// completedFeature is a closed Feature a requirement names, as far as its
// release depends on it: its last PBI or Bug and the repository of that one.
type completedFeature struct {
	ref     string
	feature issue
	below   []issue
	repo    string
	last    issue
}

// releaseCheck reports whether a release holds the completed Feature.
type releaseCheck func(context.Context, completedFeature) (bool, error)

func (c *Client) askRelease(ctx context.Context, f completedFeature) (bool, error) {
	return c.shipped(ctx, f.repo, f.last)
}

// release is what the last check of a completed Feature found, from the reads
// that hash to of.
type release struct {
	of      [sha256.Size]byte
	shipped bool
}

// rememberedRelease is askRelease, but asks again only when the Feature, its
// sub-issues or the tags changed: all three are read conditionally, while
// shipped sends a GraphQL query and tag lookups that answer 404, which count
// against the quota each time.
func (c *Client) rememberedRelease(ctx context.Context, f completedFeature) (bool, error) {
	tags, err := c.tags(ctx, f.repo)
	if err != nil {
		return false, err
	}
	data, err := json.Marshal([]any{f.feature, f.below, tags})
	if err != nil {
		return false, err
	}
	of := sha256.Sum256(data)
	c.mu.Lock()
	held, have := c.releases[f.ref]
	c.mu.Unlock()
	if have && held.of == of {
		return held.shipped, nil
	}
	shipped, err := c.shipped(ctx, f.repo, f.last)
	if err != nil {
		return false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.releases[f.ref] = release{of: of, shipped: shipped}
	return shipped, nil
}

func (c *Client) met(ctx context.Context, r requirement, released releaseCheck) (bool, error) {
	if r.feature == 0 {
		type milestone struct {
			Title string `json:"title"`
			State string `json:"state"`
		}
		milestones, err := list[milestone](ctx, c, r.repo, "/milestones", "/milestones?state=all&per_page=100")
		if err != nil {
			return false, err
		}
		return slices.ContainsFunc(milestones, func(m milestone) bool {
			return m.State == "closed" && milestoneKey(m.Title) == milestoneKey(r.milestone)
		}), nil
	}
	// A Feature is released when it is closed and a release holds its last PBI
	// or Bug.
	feature, err := c.issue(ctx, r.repo, r.feature)
	if err != nil || !feature.completed() {
		return false, err
	}
	below, err := list[issue](ctx, c, r.repo, "/issues/{n}/sub_issues",
		"/issues/"+strconv.Itoa(r.feature)+"/sub_issues?per_page=100")
	if err != nil {
		return false, err
	}
	var last *issue
	closedAt := func(i issue) time.Time {
		if i.ClosedAt == nil {
			return time.Time{}
		}
		return *i.ClosedAt
	}
	for _, i := range below {
		if i.completed() && (i.isKind("pbi") || i.isKind("bug")) && (last == nil || !closedAt(i).Before(closedAt(*last))) {
			last = &i
		}
	}
	if last == nil {
		return false, nil
	}
	repo := last.repo()
	if repo == "" {
		repo = r.repo
	}
	return released(ctx, completedFeature{
		ref: r.repo + "#" + strconv.Itoa(r.feature), feature: feature, below: below, repo: repo, last: *last,
	})
}

// shipped: the version of its milestone is tagged, or the newest release tag
// holds a merge commit of it.
func (c *Client) shipped(ctx context.Context, repo string, i issue) (bool, error) {
	if i.Milestone != nil {
		if m := versionR.FindStringSubmatch(i.Milestone.Title); m != nil {
			version := strings.TrimPrefix(m[1], "v")
			for _, tag := range []string{"v" + version, version} {
				var ref struct{}
				err := c.get(ctx, repo, "/git/ref/tags/{tag}", "/git/ref/tags/"+url.PathEscape(tag), &ref)
				if err == nil {
					return true, nil
				}
				if !errors.Is(err, ErrNotFound) {
					return false, err
				}
			}
		}
	}
	commits, err := c.mergeCommits(ctx, repo, i.Number)
	if err != nil || len(commits) == 0 {
		return false, err
	}
	tag, err := c.newestRelease(ctx, repo)
	if err != nil || tag == "" {
		return false, err
	}
	for _, sha := range commits {
		var compare struct {
			Status string `json:"status"`
		}
		err := c.get(ctx, repo, "/compare/{base}...{head}",
			"/compare/"+url.PathEscape(tag)+"..."+url.PathEscape(sha)+"?per_page=1", &compare)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		if compare.Status == "behind" || compare.Status == "identical" {
			return true, nil
		}
	}
	return false, nil
}

const mergeCommitsQuery = `query($owner:String!,$name:String!,$number:Int!,$search:String!){
repository(owner:$owner,name:$name){issue(number:$number){closedByPullRequestsReferences(includeClosedPrs:true,first:50){nodes{merged mergeCommit{oid} repository{nameWithOwner}}}}}
search(query:$search,type:ISSUE,first:100){nodes{... on PullRequest{title mergeCommit{oid}}}}}`

// mergeCommits are those of the merged pull requests that closed the issue or
// name it (#<n>) in their title.
func (c *Client) mergeCommits(ctx context.Context, repo string, number int) ([]string, error) {
	type pull struct {
		Merged      bool   `json:"merged"`
		Title       string `json:"title"`
		MergeCommit *struct {
			OID string `json:"oid"`
		} `json:"mergeCommit"`
		Repository *struct {
			NameWithOwner string `json:"nameWithOwner"`
		} `json:"repository"`
	}
	var data struct {
		Repository struct {
			Issue *struct {
				Closing struct {
					Nodes []pull `json:"nodes"`
				} `json:"closedByPullRequestsReferences"`
			} `json:"issue"`
		} `json:"repository"`
		Search struct {
			Nodes []pull `json:"nodes"`
		} `json:"search"`
	}
	owner, name, _ := strings.Cut(repo, "/")
	err := c.graphql(ctx, repo, "mergeCommits", mergeCommitsQuery, map[string]any{
		"owner": owner, "name": name, "number": number,
		"search": fmt.Sprintf("repo:%s is:pr is:merged in:title %d", repo, number),
	}, &data)
	if err != nil {
		return nil, err
	}
	var commits []string
	add := func(p pull) {
		if p.MergeCommit != nil && !slices.Contains(commits, p.MergeCommit.OID) {
			commits = append(commits, p.MergeCommit.OID)
		}
	}
	if data.Repository.Issue != nil {
		for _, p := range data.Repository.Issue.Closing.Nodes {
			if p.Merged && p.Repository != nil && strings.EqualFold(p.Repository.NameWithOwner, repo) {
				add(p)
			}
		}
	}
	for _, p := range data.Search.Nodes {
		if strings.Contains(p.Title, fmt.Sprintf("(#%d)", number)) {
			add(p)
		}
	}
	return commits, nil
}

type tag struct {
	Name   string `json:"name"`
	Commit struct {
		SHA string `json:"sha"`
	} `json:"commit"`
}

func (c *Client) tags(ctx context.Context, repo string) ([]tag, error) {
	return list[tag](ctx, c, repo, "/tags", "/tags?per_page=100")
}

// newestRelease is the highest v<x.y.z> tag; a pre-release is none.
func (c *Client) newestRelease(ctx context.Context, repo string) (string, error) {
	tags, err := c.tags(ctx, repo)
	if err != nil {
		return "", err
	}
	newest, version := "", [3]int{-1}
	for _, t := range tags {
		m := releaseTagR.FindStringSubmatch(t.Name)
		if m == nil {
			continue
		}
		var v [3]int
		for i := range v {
			v[i], _ = strconv.Atoi(m[i+1])
		}
		if slices.Compare(v[:], version[:]) > 0 {
			newest, version = t.Name, v
		}
	}
	return newest, nil
}

// Handover adds the label agent:handover to the item and one comment with the
// reason. Adding a label twice changes nothing, so a retry after a failed
// comment repeats no label.
func (c *Client) Handover(ctx context.Context, item store.ItemRef, reason string) error {
	if err := c.Mark(ctx, item); err != nil {
		return err
	}
	n := strconv.Itoa(item.Number)
	return c.post(ctx, item.Repo, "/issues/{n}/comments", "/issues/"+n+"/comments",
		map[string]any{"body": "Handed over to a person by the partition dispatcher: " + reason + "."})
}

// Mark adds the label agent:handover to the item, without a comment.
func (c *Client) Mark(ctx context.Context, item store.ItemRef) error {
	return c.post(ctx, item.Repo, "/issues/{n}/labels", "/issues/"+strconv.Itoa(item.Number)+"/labels",
		map[string]any{"labels": []string{HandoverLabel}})
}

// Resume removes the label of a handover. A label someone removed already is
// no error.
func (c *Client) Resume(ctx context.Context, item store.ItemRef) error {
	n := strconv.Itoa(item.Number)
	_, err := c.installation(ctx, item.Repo, "core", request{
		method: http.MethodDelete, route: "/repos/{repo}/issues/{n}/labels/{name}",
		url:   c.apiURL + "/repos/" + item.Repo + "/issues/" + n + "/labels/" + url.PathEscape(HandoverLabel),
		scope: scopeIssues,
	})
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// closeMark starts the comment of a close, so that a repeated close finds it.
func closeMark(pull int) string { return fmt.Sprintf("<!-- partition: closed by #%d -->", pull) }

// Close closes the issue of an item as completed, after one comment that names
// the merged pull request. An issue that is closed already, gone or
// transferred is left alone. The comment comes first and carries a mark: a
// repeat after a failed close finds the issue open and the comment there.
func (c *Client) Close(ctx context.Context, item store.ItemRef, pull int) error {
	i, err := c.issue(ctx, item.Repo, item.Number)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if i.State != "open" || (i.repo() != "" && !strings.EqualFold(i.repo(), item.Repo)) {
		return nil
	}
	n := strconv.Itoa(item.Number)
	comments, err := list[struct {
		Body string `json:"body"`
	}](ctx, c, item.Repo, "/issues/{n}/comments", "/issues/"+n+"/comments?per_page=100")
	if err != nil {
		return err
	}
	said := false
	for _, co := range comments {
		said = said || strings.HasPrefix(co.Body, closeMark(pull))
	}
	if !said {
		if err := c.post(ctx, item.Repo, "/issues/{n}/comments", "/issues/"+n+"/comments", map[string]any{
			"body": fmt.Sprintf("%s\nThe partition dispatcher closes this issue as completed after the merged pull request #%d.", closeMark(pull), pull),
		}); err != nil {
			return err
		}
	}
	return c.write(ctx, http.MethodPatch, item.Repo, "/issues/{n}", "/issues/"+n,
		map[string]any{"state": "closed", "state_reason": "completed"})
}

// Mirror does nothing: an issue on GitHub has no status to set.
func (c *Client) Mirror(context.Context, store.ItemRef, string) error { return nil }
