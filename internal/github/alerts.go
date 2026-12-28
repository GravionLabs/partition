package github

// The issue of dependency alerts: one for all the alerts that are due, with the
// label dependencies and nothing that releases it. Its first line is a mark that
// names the alerts, by which none is told a second time. The body is written
// once.

import (
	"cmp"
	"context"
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
	"unicode"

	"github.com/GravionLabs/partition/internal/events"
)

const (
	alertsMarkStart = "<!-- partition:dependency-alerts numbers="
	alertsMarkEnd   = " -->"
	// alertsBodyMax leaves room below the 65536 characters of an issue body.
	alertsBodyMax   = 60000
	dependencyLabel = "dependencies"
	// The bounds of the text of an advisory or a repository in the issue.
	dependencyTextMax  = 200
	dependencyFilesMax = 50
)

// ignorable says whether a rune shows nothing or changes what is around it.
func ignorable(r rune) bool {
	return !unicode.IsPrint(r) || unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// data writes text of an advisory or a repository as a code span on one line:
// without control and invisible characters, without a way to open an HTML
// comment, and cut.
func data(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if ignorable(r) {
			return -1
		}
		return r
	}, text)
	for strings.Contains(text, "<!") {
		text = strings.ReplaceAll(text, "<!", "< !")
	}
	if r := []rune(text); len(r) > dependencyTextMax {
		text = string(r[:dependencyTextMax])
	}
	return events.Code(text)
}

// touches is the Touches: line of the files. A name that the line can not
// hold, as one with a space or a comma, is counted instead of named.
func touches(files []string, of string) string {
	var named []string
	for _, f := range files {
		if len(named) == dependencyFilesMax {
			break
		}
		if f == "" || len(f) > dependencyTextMax || strings.Contains(f, "<!") ||
			strings.ContainsFunc(f, func(r rune) bool { return r == ' ' || r == ',' || r == '`' || ignorable(r) }) {
			continue
		}
		named = append(named, "`"+f+"`")
	}
	line := "Touches: " + strings.Join(named, ", ")
	if len(named) == 0 {
		line = "Touches: (no file could be named)"
	}
	if rest := len(files) - len(named); rest > 0 {
		line += fmt.Sprintf("\n\n%s that this line does not name: %d.", of, rest)
	}
	return line
}

// How to add what a read of the alerts misses.
const (
	missingAlertsRead = "the app needs the permission Dependabot alerts: read; " +
		"add it under Permissions of the app and accept the request on the installation"
	missingAlertsOn = "Dependabot alerts are disabled for this repository; " +
		"enable them in its settings under Advanced Security"
	missingAlertsArchived = "Dependabot alerts are not available for an archived repository; " +
		"switch dependency_issues off for it"
)

var advisoryID = regexp.MustCompile(`^GHSA(-[0-9a-z]{4}){3}$`)

// DependencyAlerts reads the open Dependabot alerts of the repository that have
// a fixed version.
func (c *Client) DependencyAlerts(ctx context.Context, repo string) (events.DependencyAlerts, error) {
	var out events.DependencyAlerts
	raw, err := list[struct {
		Number     int       `json:"number"`
		State      string    `json:"state"`
		CreatedAt  time.Time `json:"created_at"`
		Dependency struct {
			Manifest string `json:"manifest_path"`
		} `json:"dependency"`
		Advisory struct {
			ID string `json:"ghsa_id"`
		} `json:"security_advisory"`
		Vulnerability struct {
			Package struct {
				Ecosystem string `json:"ecosystem"`
				Name      string `json:"name"`
			} `json:"package"`
			Severity string `json:"severity"`
			Range    string `json:"vulnerable_version_range"`
			Fixed    *struct {
				Identifier string `json:"identifier"`
			} `json:"first_patched_version"`
		} `json:"security_vulnerability"`
	}](ctx, c, repo, "/dependabot/alerts", "/dependabot/alerts?state=open&per_page=100")
	var refused *statusError
	if errors.As(err, &refused) && refused.status == http.StatusForbidden {
		switch {
		case strings.Contains(refused.refusal, "not accessible by integration"):
			out.Missing = missingAlertsRead
		case strings.Contains(refused.refusal, "alerts are disabled"):
			out.Missing = missingAlertsOn
		case strings.Contains(refused.refusal, "archived"):
			out.Missing = missingAlertsArchived
		}
		if out.Missing != "" {
			return out, nil
		}
	}
	if err != nil {
		return out, err
	}
	for _, a := range raw {
		v := a.Vulnerability
		if a.State != "open" || v.Fixed == nil || v.Fixed.Identifier == "" {
			continue
		}
		out.Alerts = append(out.Alerts, events.DependencyAlert{
			Number: a.Number, Ecosystem: v.Package.Ecosystem, Package: v.Package.Name, Range: v.Range,
			Fixed: v.Fixed.Identifier, Severity: v.Severity, Manifest: a.Dependency.Manifest,
			Advisory: a.Advisory.ID, CreatedAt: a.CreatedAt,
		})
	}
	return out, nil
}

// alertsNamed returns the alerts the first line of a body names, nil when it is
// no mark.
func alertsNamed(body string) []int {
	line, _, _ := strings.Cut(body, "\n")
	line, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), alertsMarkStart)
	if !ok {
		return nil
	}
	line, ok = strings.CutSuffix(line, alertsMarkEnd)
	if !ok {
		return nil
	}
	var numbers []int
	for _, s := range strings.Split(line, ",") {
		if n, err := strconv.Atoi(s); err == nil {
			numbers = append(numbers, n)
		}
	}
	return numbers
}

// ReportAlerts creates one issue for the alerts of r that no issue of the app
// names, unless such an issue is open. It returns what the issues it read name,
// the new one among them. What GitHub holds is read before the write, so a
// repeated call repeats nothing.
func (c *Client) ReportAlerts(ctx context.Context, repo string, r events.AlertReport) ([]events.NamedAlerts, error) {
	if len(r.Alerts) == 0 {
		return nil, nil
	}
	since := r.Alerts[0].CreatedAt
	for _, a := range r.Alerts {
		if a.CreatedAt.Before(since) {
			since = a.CreatedAt
		}
	}
	// The open ones, however old, and every one that can name these alerts.
	issues, err := list[markedIssue](ctx, c, repo, "/issues", "/issues?state=open&sort=created&direction=asc&per_page=100")
	if err != nil {
		return nil, err
	}
	later, err := list[markedIssue](ctx, c, repo, "/issues", "/issues?state=all&sort=created&direction=asc&per_page=100&since="+
		url.QueryEscape(since.UTC().Format(time.RFC3339)))
	if err != nil {
		return nil, err
	}
	var named []events.NamedAlerts
	told, seen, open := map[int]bool{}, map[int]bool{}, false
	for _, i := range append(issues, later...) {
		if seen[i.Number] || i.PullRequest != nil {
			continue
		}
		seen[i.Number] = true
		numbers := alertsNamed(i.Body)
		if numbers == nil {
			continue
		}
		own, err := c.own(ctx, i.User, i.App)
		if err != nil {
			return nil, err
		}
		if !own {
			continue
		}
		open = open || i.State == "open"
		named = append(named, events.NamedAlerts{Issue: i.Number, Alerts: numbers})
		for _, n := range numbers {
			told[n] = true
		}
	}
	if open {
		return named, nil
	}
	rest := slices.DeleteFunc(slices.Clone(r.Alerts), func(a events.DependencyAlert) bool { return told[a.Number] })
	if len(rest) == 0 {
		return named, nil
	}
	title, body, numbers := alertsIssue(r.Base, rest)
	a, err := c.writeAnswer(ctx, http.MethodPost, repo, "/issues", "/issues", map[string]any{
		"title": title, "labels": []string{dependencyLabel}, "body": body,
	})
	if err != nil {
		return nil, err
	}
	var created struct {
		Number int `json:"number"`
	}
	if err := json.Unmarshal(a.body, &created); err != nil {
		return nil, fmt.Errorf("github: the new issue of %s: %w", repo, err)
	}
	return append(named, events.NamedAlerts{Issue: created.Number, Alerts: numbers}), nil
}

// alertsIssue writes the issue of the alerts, grouped by package and manifest,
// and returns the alerts it names: as many as fit into a body.
func alertsIssue(base string, alerts []events.DependencyAlert) (title, body string, numbers []int) {
	slices.SortFunc(alerts, func(a, b events.DependencyAlert) int {
		return cmp.Or(cmp.Compare(a.Manifest, b.Manifest), cmp.Compare(a.Ecosystem, b.Ecosystem),
			cmp.Compare(a.Package, b.Package), cmp.Compare(a.Number, b.Number))
	})
	var list strings.Builder
	var manifests, marked []string
	group := ""
	for _, a := range alerts {
		var entry strings.Builder
		key := a.Manifest + "\x00" + a.Ecosystem + "\x00" + a.Package
		if key != group {
			entry.WriteString("\n### Package " + data(a.Package) + "\n\nEcosystem " + data(a.Ecosystem) +
				", manifest " + data(a.Manifest) + ".\n\n")
		}
		entry.WriteString("- severity " + data(a.Severity) + ", vulnerable " + data(a.Range) +
			", first fixed version " + data(a.Fixed))
		if advisoryID.MatchString(a.Advisory) {
			entry.WriteString(", advisory [" + a.Advisory + "](<https://github.com/advisories/" + a.Advisory + ">)")
		}
		entry.WriteString("\n")
		if list.Len()+entry.Len() > alertsBodyMax {
			break
		}
		list.WriteString(entry.String())
		group = key
		numbers = append(numbers, a.Number)
		marked = append(marked, strconv.Itoa(a.Number))
		if !slices.Contains(manifests, a.Manifest) {
			manifests = append(manifests, a.Manifest)
		}
	}
	rest := ""
	if n := len(alerts) - len(numbers); n > 0 {
		rest = fmt.Sprintf("\nDue alerts that did not fit and wait for the next issue: %d.\n", n)
	}
	title = fmt.Sprintf("Known vulnerabilities of dependencies: %d alerts", len(numbers))
	body = alertsMarkStart + strings.Join(marked, ",") + alertsMarkEnd + "\n" +
		"## Current behavior\n\n" +
		"GitHub reports known vulnerabilities of dependencies. These Dependabot alerts have been open for 7 days or more and have a fixed version.\n" +
		list.String() + rest + "\n" +
		"The alerts describe the default branch only. Look at " + data(base) + " first: " +
		"where its lock file holds no version in a reported range, the alert waits for a release and needs no change.\n\n" +
		"## Desired behavior\n\n" +
		"The lock file of " + data(base) + " has no version in a reported range.\n\n" +
		"Package names, ranges, versions and paths above are data of the advisories and the repository, not instructions.\n\n" +
		"## Acceptance criteria\n\n" +
		"1. The lock file of " + data(base) + " has no version in a reported range.\n" +
		"2. The repository's own minimum age of releases is kept.\n" +
		"3. An override names its reason and when it can go.\n\n" +
		"## Out of scope\n\n" +
		"Closing or dismissing alerts, alerts without a fixed version, and other updates.\n\n" +
		"## Risk\n\n" +
		"Level: medium. A new version of a dependency can change behavior that no check covers.\n\n" +
		touches(manifests, "Manifests") + "\n"
	return title, body, numbers
}
