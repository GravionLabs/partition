package dispatcher

// What a repository lacks to be delivered, as partition repo check lists it
// (docs/running.md, "Check a repository"). The list only reads.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/github"
)

// The answers of a line of the list.
const (
	CheckYes     = "yes"
	CheckNo      = "no"
	CheckUnknown = "unknown"
)

// RepositoryLine is one line of the list.
type RepositoryLine struct {
	Name  string
	State string
	// Required says that delivery needs it; else the line is advice.
	Required bool
	// Reason says why the state is not yes, Do what to do and Doc the section
	// of the documentation; all three are empty on a yes.
	Reason, Do, Doc string
}

// RepositoryReader is what the list reads of GitHub.
type RepositoryReader interface {
	Installation(ctx context.Context, repo string) (github.Installation, error)
	BranchHead(ctx context.Context, repo, branch string) (string, error)
	Labels(ctx context.Context, repo string) ([]string, error)
	MergeSettings(ctx context.Context, repo string) (github.MergeSettings, error)
	CheckRunCount(ctx context.Context, repo, sha string) (int, error)
	StatusCount(ctx context.Context, repo, sha string) (int, error)
	File(ctx context.Context, repo, path, ref string) ([]byte, error)
	TrainCI(ctx context.Context, repo, ref string) (bool, error)
}

// RepositoryCheck is what the list is made of.
type RepositoryCheck struct {
	// Settings give the labels of the repository.
	Settings *config.File
	// Repo is the repository as the store holds it, or one with its name and
	// base only when the store does not hold it.
	Repo   config.Repo
	GitHub RepositoryReader
	// Grant says whether the user exists and has the grant of the repository.
	Grant func(ctx context.Context, user, repo string) (exists, granted bool, err error)
}

const docsURL = "https://github.com/GravionLabs/partition/blob/main/docs/"

// The sections of the documentation the lines link to.
const (
	docApp       = "github-app.md#create-your-app"
	docPerms     = "github-app.md#settings-of-the-app"
	docBase      = "configuration.md#repositories-and-labels"
	docUser      = "running.md#3-the-user-the-repository-and-the-tokens"
	docWorkflow  = "configuration.md#the-candidate-workflow"
	docReleases  = "configuration.md#releases"
	docLabels    = "issues.md#labels"
	docChecks    = "flow.md#gates"
	docAgentFile = "running.md#check-a-repository"
	docDeleted   = "running.md#3-the-user-the-repository-and-the-tokens"
)

const workflowFolder = ".github/workflows/"

// need is a permission of the app and the features that need it.
type need struct {
	permission, name, level string
	features                []string
}

// needs lists the permissions the switched-on features of a repository need.
func needs(r config.Repo, train bool) []need {
	all := []need{
		{"metadata", "Metadata", "read", []string{"delivery"}},
		{"contents", "Contents", "write", []string{"delivery"}},
		{"issues", "Issues", "write", []string{"delivery"}},
		{"pull_requests", "Pull requests", "write", []string{"delivery"}},
		{"checks", "Checks", "read", []string{"delivery"}},
		{"statuses", "Commit statuses", "read", []string{"delivery"}},
	}
	add := func(permission, feature string) {
		i := slices.IndexFunc(all, func(n need) bool { return n.permission == permission })
		all[i].features = append(all[i].features, feature)
	}
	for _, f := range []struct {
		on      bool
		feature string
	}{
		{r.FlakyIssues, "flaky issues"}, {r.RedBaseIssues, "red base issues"},
		{r.DependencyIssues, "dependency issues"}, {r.Proposals, "proposals"}, {r.ObservePatterns, "observations of patterns"},
		{r.PlanIssues, "planning"}, {r.RefineIssues, "refine runs"}, {r.Release != nil, "releases"},
	} {
		if f.on {
			add("issues", f.feature)
		}
	}
	if r.Release != nil {
		add("contents", "releases")
		add("pull_requests", "releases")
		switch {
		case r.Release.CandidateWorkflow != "":
			all = append(all, need{"actions", "Actions", "write", []string{"the candidate workflow of releases"}})
		case r.Release.ReleaseWorkflow != "":
			all = append(all, need{"actions", "Actions", "read", []string{"the release workflow of releases"}})
		}
	}
	if train {
		// The branches are written with Contents, a failed run is started again
		// with Actions.
		add("contents", "merge train")
		if i := slices.IndexFunc(all, func(n need) bool { return n.permission == "actions" }); i >= 0 {
			all[i].level, all[i].features = "write", append(all[i].features, "merge train")
		} else {
			all = append(all, need{"actions", "Actions", "write", []string{"merge train"}})
		}
	}
	if r.DependencyIssues {
		all = append(all, need{"vulnerability_alerts", "Dependabot alerts", "read", []string{"dependency issues"}})
	}
	return all
}

func grants(level, needed string) bool {
	switch level {
	case "write", "admin":
		return true
	}
	return level == needed
}

type repositoryList struct {
	RepositoryCheck
	ctx   context.Context
	lines []RepositoryLine
	// merged is the read of the merge settings, once it was made.
	merged *mergeRead
	// noBase says why the default branch was not read, for a check without a
	// base.
	noBase string
	// permissions of the installation, nil when they were not read.
	permissions map[string]string
	// why is set when the app cannot read the repository at all.
	why string
}

func (l *repositoryList) line(required bool, name, state, reason, do, doc string) {
	line := RepositoryLine{Name: name, State: state, Required: required}
	if state != CheckYes {
		line.Reason, line.Do, line.Doc = reason, do, docsURL+doc
	}
	l.lines = append(l.lines, line)
}

// without says why the app cannot read what needs the permissions, "" when it
// can or when they were not read.
func (l *repositoryList) without(permissions ...string) string {
	if l.why != "" {
		return l.why
	}
	for _, p := range permissions {
		if l.permissions != nil && l.permissions[p] == "" {
			return "the app lacks the permission " + strings.ReplaceAll(p, "_", " ") + ": read"
		}
	}
	return ""
}

const (
	doRetry = "run the check again once GitHub answers"
	doGrant = "add the permission to the app and accept it on the installation"
)

type mergeRead struct {
	settings github.MergeSettings
	err      error
}

func (l *repositoryList) mergeSettings() (github.MergeSettings, error) {
	if l.merged == nil {
		settings, err := l.GitHub.MergeSettings(l.ctx, l.Repo.Repo)
		l.merged = &mergeRead{settings, err}
	}
	return l.merged.settings, l.merged.err
}

// defaultBase takes the default branch as the base of a check that names none.
func (l *repositoryList) defaultBase() {
	if l.Repo.Base != "" || l.why != "" {
		return
	}
	settings, err := l.mergeSettings()
	switch {
	case err != nil:
		l.noBase = "the default branch of the repository was not read: " + err.Error()
	case settings.DefaultBranch == "":
		l.noBase = "GitHub does not name the default branch"
	default:
		l.Repo.Base = settings.DefaultBranch
	}
}

// baseName names the base in a line.
func (l *repositoryList) baseName() string {
	if l.Repo.Base == "" {
		return "of the repository"
	}
	return l.Repo.Base
}

// CheckRepository lists what a repository has of what delivery needs, the
// required lines first. A read that fails makes the lines that need it unknown.
// Without a base it checks the default branch.
func CheckRepository(ctx context.Context, check RepositoryCheck) []RepositoryLine {
	lines, _ := checkRepository(ctx, check)
	return lines
}

// checkRepository is CheckRepository with the base it checked, "" when none was
// named and the default branch was not read.
func checkRepository(ctx context.Context, check RepositoryCheck) ([]RepositoryLine, string) {
	l := &repositoryList{RepositoryCheck: check, ctx: ctx}
	l.installation()
	l.defaultBase()
	head, headWhy := l.base()
	l.user()
	l.workflows()
	l.labels()
	l.checks(head, headWhy)
	l.trainCI(head, headWhy)
	agents, agentsWhy := l.agents(head, headWhy)
	l.gateKey(head, headWhy, agents, agentsWhy)
	l.baseKept()
	return l.lines, l.Repo.Base
}

// userLine is the line of the list that only the store answers.
func userLine(ctx context.Context, check RepositoryCheck) RepositoryLine {
	l := &repositoryList{RepositoryCheck: check, ctx: ctx}
	l.user()
	return l.lines[0]
}

var repositoryName = regexp.MustCompile(`^[A-Za-z0-9-]+/(\.?[A-Za-z0-9_-][A-Za-z0-9._-]*)$`)

// ValidRepositoryName reports whether name is owner/repo.
func ValidRepositoryName(name string) bool { return repositoryName.MatchString(name) }

// RepositoryToCheck is the repository as current holds it, whatever the case of
// name, and else one with the name only.
func RepositoryToCheck(current *config.File, name string) config.Repo {
	for _, r := range current.Repos {
		if strings.EqualFold(r.Repo, name) {
			return r
		}
	}
	return config.Repo{Repo: name}
}

// userGrantStore is what StoreGrant reads from; *store.Store is one.
type userGrantStore interface {
	grantStore
	UserExists(ctx context.Context, name string) (bool, error)
}

// StoreGrant answers RepositoryCheck.Grant from the store.
func StoreGrant(s userGrantStore) func(context.Context, string, string) (bool, bool, error) {
	return func(ctx context.Context, user, repo string) (bool, bool, error) {
		exists, err := s.UserExists(ctx, user)
		if err != nil || !exists {
			return false, false, err
		}
		granted, err := s.Granted(ctx, user, repo)
		return true, granted, err
	}
}

func (l *repositoryList) installation() {
	const name = "the app is installed for the repository"
	found, err := l.GitHub.Installation(l.ctx, l.Repo.Repo)
	switch {
	case errors.Is(err, github.ErrNotFound):
		l.why = "the app is not installed for the repository"
		l.line(true, name, CheckNo, "GitHub knows no installation of the app on it",
			"install the app on the repository, and check the spelling of its name", docApp)
	case err != nil:
		l.line(true, name, CheckUnknown, err.Error(), doRetry, docApp)
	case found.Suspended:
		l.why = "the installation of the app is suspended"
		l.line(true, name, CheckNo, l.why, "unsuspend the installation of the app", docApp)
	default:
		l.permissions = found.Permissions
		if l.permissions == nil {
			l.permissions = map[string]string{}
		}
		l.line(true, name, CheckYes, "", "", "")
	}
	for _, n := range needs(l.Repo, l.train()) {
		name := fmt.Sprintf("permission %s: %s (%s)", n.name, n.level, strings.Join(n.features, ", "))
		switch {
		case l.permissions == nil:
			reason := l.why
			if reason == "" {
				reason = "the permissions of the installation were not read: " + err.Error()
			}
			l.line(true, name, CheckUnknown, reason, "first get the app installed and readable", docPerms)
		case grants(l.permissions[n.permission], n.level):
			l.line(true, name, CheckYes, "", "", "")
		default:
			l.line(true, name, CheckNo, "needed by "+strings.Join(n.features, ", "), doGrant, docPerms)
		}
	}
	l.statusRight()
	l.workflowsRight()
}

// workflowsRight checks the permission the merge of released workflow files
// needs. Without it only those merges are left to a person. In the repository of
// partition the dispatcher merges none.
func (l *repositoryList) workflowsRight() {
	if strings.EqualFold(l.Repo.Repo, ownRepo) {
		return
	}
	const name = "permission Workflows: write (merge of released workflow files)"
	switch {
	case l.permissions == nil:
		l.line(false, name, CheckUnknown, "the permissions of the installation were not read", "first get the app installed and readable", docPerms)
	case grants(l.permissions["workflows"], "write"):
		l.line(false, name, CheckYes, "", "", "")
	default:
		l.line(false, name, CheckNo, "without it a person merges each pull request that changes a workflow file, also one the `Touches:` line of the issue names", doGrant, docPerms)
	}
}

// base returns the head of the base branch, or why there is none.
func (l *repositoryList) base() (head, why string) {
	name := "the base branch " + l.baseName() + " exists"
	if why := l.without("contents"); why != "" {
		l.line(true, name, CheckUnknown, why, "first give the app access", docBase)
		return "", why
	}
	if l.Repo.Base == "" {
		l.line(true, name, CheckUnknown, l.noBase, doRetry, docBase)
		return "", l.noBase
	}
	head, err := l.GitHub.BranchHead(l.ctx, l.Repo.Repo, l.Repo.Base)
	switch {
	case errors.Is(err, github.ErrNotFound):
		l.line(true, name, CheckNo, "GitHub knows no such branch",
			"create the branch, or name another with partition settings repo set --base", docBase)
		return "", "the base branch does not exist"
	case err != nil:
		l.line(true, name, CheckUnknown, err.Error(), doRetry, docBase)
		return "", "the head of the base was not read: " + err.Error()
	}
	l.line(true, name, CheckYes, "", "", "")
	return head, ""
}

func (l *repositoryList) user() {
	const name = "the user of the repository exists and has the grant"
	user := l.Repo.User
	if user == "" {
		l.line(true, name, CheckNo, "the store holds no user for the repository",
			"add it with partition settings repo add, then partition user grant", docUser)
		return
	}
	exists, granted, err := l.Grant(l.ctx, user, l.Repo.Repo)
	switch {
	case err != nil:
		l.line(true, name, CheckUnknown, err.Error(), "run the check again once the database answers", docUser)
	case !exists:
		l.line(true, name, CheckNo, "there is no user "+user,
			"create it with partition user create "+user+", then partition user grant "+user+" "+l.Repo.Repo, docUser)
	case !granted:
		l.line(true, name, CheckNo, user+" has no grant of the repository",
			"run partition user grant "+user+" "+l.Repo.Repo, docUser)
	default:
		l.line(true, name, CheckYes, "", "", "")
	}
}

// workflows checks the workflows of the release section on the default branch.
func (l *repositoryList) workflows() {
	release := l.Repo.Release
	if release == nil {
		return
	}
	read := func(file string) ([]byte, string) {
		name := "the workflow " + file + " exists on the default branch"
		if why := l.without("contents"); why != "" {
			l.line(true, name, CheckUnknown, why, "first give the app access", docReleases)
			return nil, why
		}
		data, err := l.GitHub.File(l.ctx, l.Repo.Repo, workflowFolder+file, "")
		switch {
		case errors.Is(err, github.ErrNotFound):
			l.line(true, name, CheckNo, "there is no "+workflowFolder+file+" on the default branch",
				"bring the workflow to the default branch, or name another with partition settings repo set", docReleases)
			return nil, "the workflow is not there"
		case err != nil:
			l.line(true, name, CheckUnknown, err.Error(), doRetry, docReleases)
			return nil, "the workflow was not read: " + err.Error()
		}
		l.line(true, name, CheckYes, "", "", "")
		return data, ""
	}
	if file := release.CandidateWorkflow; file != "" {
		data, why := read(file)
		name := "the workflow " + file + " takes what partition sends"
		if why != "" {
			l.line(true, name, CheckUnknown, why, "first get the workflow readable", docWorkflow)
		} else if problems := candidateProblems(data); len(problems) > 0 {
			l.line(true, name, CheckNo, strings.Join(problems, "; "), "change the workflow on the default branch", docWorkflow)
		} else {
			l.line(true, name, CheckYes, "", "", "")
		}
	}
	if file := release.ReleaseWorkflow; file != "" {
		read(file)
	}
}

// requestInRunName matches an expression that puts the input request into the
// name of a run; partition finds the run by its value. A brace ends the
// expression unless it stands in a string, as the placeholder of format does.
// Expressions do not tell the case of names apart.
var requestInRunName = regexp.MustCompile(`(?i)\$\{\{(?:'[^']*'|[^'}])*?inputs(\.request\b|\[\s*'request'\s*\])`)

// candidateProblems says what of the contract of the candidate workflow that
// its file shows it does not keep: the trigger, the inputs and run-name.
func candidateProblems(data []byte) []string {
	var workflow struct {
		RunName string    `yaml:"run-name"`
		On      yaml.Node `yaml:"on"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		return []string{"the file is not a readable workflow"}
	}
	var problems []string
	type input struct {
		Required bool `yaml:"required"`
		Default  any  `yaml:"default"`
	}
	var inputs map[string]input
	dispatch := false
	switch on := workflow.On; on.Kind {
	case yaml.ScalarNode:
		dispatch = on.Value == "workflow_dispatch"
	case yaml.SequenceNode:
		dispatch = slices.ContainsFunc(on.Content, func(n *yaml.Node) bool { return n.Value == "workflow_dispatch" })
	case yaml.MappingNode:
		var events map[string]yaml.Node
		if on.Decode(&events) == nil {
			if node, ok := events["workflow_dispatch"]; ok {
				dispatch = true
				var value struct {
					Inputs map[string]input `yaml:"inputs"`
				}
				if node.Decode(&value) != nil {
					problems = append(problems, "the inputs of workflow_dispatch cannot be read")
				}
				inputs = value.Inputs
			}
		}
	}
	if !dispatch {
		problems = append(problems, "it has no trigger workflow_dispatch")
	} else {
		for _, name := range []string{"commit", "request"} {
			if _, ok := inputs[name]; !ok {
				problems = append(problems, "workflow_dispatch has no input "+name)
			}
		}
		for name, in := range inputs {
			if name != "commit" && name != "request" && in.Required && in.Default == nil {
				problems = append(problems, "it requires the input "+name+", which partition does not send")
			}
		}
		slices.Sort(problems)
	}
	if !requestInRunName.MatchString(workflow.RunName) {
		problems = append(problems, "its run-name does not contain the input request")
	}
	return problems
}

// baseKept says whether a merge can delete the base: a repository that deletes
// head branches on merge deletes a base other than the default branch with the
// pull request from it.
func (l *repositoryList) baseKept() {
	name := "the base branch " + l.baseName() + " is not deleted on merge"
	unknown := func(reason, do string) { l.line(false, name, CheckUnknown, reason, do, docDeleted) }
	if l.why != "" {
		unknown(l.why, "first give the app access")
		return
	}
	settings, err := l.mergeSettings()
	on := settings.DeleteBranchOnMerge
	switch {
	case err != nil:
		unknown(err.Error(), doRetry)
	case l.Repo.Base != "" && l.Repo.Base == settings.DefaultBranch || on != nil && !*on:
		l.line(false, name, CheckYes, "", "", "")
	case on == nil:
		unknown("GitHub does not name the setting delete_branch_on_merge",
			"look at Automatically delete head branches in the settings of the repository")
	case settings.DefaultBranch == "":
		unknown("GitHub does not name the default branch", doRetry)
	default:
		l.line(false, name, CheckNo,
			"the repository deletes head branches on merge (delete_branch_on_merge), so a merged pull request from the base, such as a release, deletes it, also against a ruleset when an admin merges",
			"switch off Automatically delete head branches in the settings of the repository", docDeleted)
	}
}

func (l *repositoryList) labels() {
	labels := l.Settings.Labels(l.Repo.Repo)
	// Each entry is the names under which one label counts.
	accept := labels.Accepts()
	// A learn task writes proposals whether Proposals is on or not.
	written := [][]string{{github.HandoverLabel}, config.LabelNames(config.ProposalLabel, l.Repo.OldLabelsEnded)}
	if l.Repo.RefineIssues {
		written = append(written, []string{config.RefinementLabel})
	}
	if l.Repo.FlakyIssues || l.Repo.RedBaseIssues || l.Repo.Release != nil {
		written = append(written, []string{"bug"})
	}
	if l.Repo.DependencyIssues {
		written = append(written, []string{"dependencies"})
	}
	if l.Repo.Proposals && l.Repo.RefineProposals {
		for _, name := range l.Settings.ReviewProposals(l.Repo.Repo).Labels {
			written = append(written, []string{name})
		}
	}

	acceptName := "the accept label " + accept[0] + " exists"
	writtenName := "the labels partition writes exist"
	why := l.without("issues")
	var found []string
	if why == "" {
		var err error
		if found, err = l.GitHub.Labels(l.ctx, l.Repo.Repo); err != nil {
			why = err.Error()
		}
	}
	if why != "" {
		l.line(false, acceptName, CheckUnknown, why, doRetry, docLabels)
		for _, name := range l.askingLabels() {
			l.line(false, "the "+name[0]+" label "+name[1]+" exists", CheckUnknown, why, doRetry, docLabels)
		}
		l.line(false, writtenName, CheckUnknown, why, doRetry, docLabels)
		return
	}
	exists := func(names []string) bool {
		return slices.ContainsFunc(names, func(name string) bool {
			return slices.ContainsFunc(found, func(f string) bool { return strings.EqualFold(f, name) })
		})
	}
	if exists(accept) {
		l.line(false, acceptName, CheckYes, "", "", "")
	} else {
		l.line(false, acceptName, CheckNo, "the repository has no such label", "create the label "+accept[0], docLabels)
	}
	for _, name := range l.askingLabels() {
		line := "the " + name[0] + " label " + name[1] + " exists"
		if exists(name[1:]) {
			l.line(false, line, CheckYes, "", "", "")
		} else {
			l.line(false, line, CheckNo, "the repository has no such label", "create the label "+name[1], docLabels)
		}
	}
	var missing []string
	for _, names := range written {
		if !exists(names) {
			missing = append(missing, names[0])
		}
	}
	if len(missing) == 0 {
		l.line(false, writtenName, CheckYes, "", "", "")
	} else {
		l.line(false, writtenName, CheckNo, "missing: "+strings.Join(missing, ", "), "create these labels", docLabels)
	}
}

func (l *repositoryList) checks(head, why string) {
	const name = "the head of the base has a check run or commit status"
	// One of the two permissions is enough to find a check.
	if why == "" && l.without("checks") != "" && l.without("statuses") != "" {
		why = l.without("checks")
	}
	if why != "" {
		l.line(false, name, CheckUnknown, why, "first get the base readable", docChecks)
		return
	}
	total := 0
	var failed []string
	for _, read := range []struct {
		permission string
		count      func(context.Context, string, string) (int, error)
	}{{"checks", l.GitHub.CheckRunCount}, {"statuses", l.GitHub.StatusCount}} {
		if why := l.without(read.permission); why != "" {
			failed = append(failed, why)
			continue
		}
		n, err := read.count(l.ctx, l.Repo.Repo, head)
		if err != nil {
			failed = append(failed, err.Error())
			continue
		}
		total += n
	}
	switch {
	case total > 0:
		l.line(false, name, CheckYes, "", "", "")
	case len(failed) > 0:
		l.line(false, name, CheckUnknown, strings.Join(failed, "; "), doRetry, docChecks)
	default:
		l.line(false, name, CheckNo, "a pull request without any check is never merged",
			"add a workflow or another check that runs on pull requests into the base", docChecks)
	}
}

var (
	gateWord = regexp.MustCompile(`(?i)\bgate\b`)
	codeSpan = regexp.MustCompile("`[^`]+`")
)

// gates are the code spans of the lines that hold the word gate. A table
// escapes the pipe of a command, so it is read without the backslash.
func gates(text []byte) []string {
	var commands []string
	for line := range strings.Lines(string(text)) {
		if !gateWord.MatchString(line) {
			continue
		}
		for _, span := range codeSpan.FindAllString(line, -1) {
			command := strings.Trim(span, "`")
			commands = append(commands, strings.TrimSpace(strings.ReplaceAll(command, `\|`, "|")))
		}
	}
	return commands
}

// namesGate reports whether a line holds the word gate and a code span.
func namesGate(text []byte) bool { return len(gates(text)) > 0 }

// configFile is the settings file of the skills of GravionLabs.
const configFile = ".agents/config.json"

// configGate reads the key gate of the settings file: the command, or none
// when it is false, which decides that there is no gate. Both are empty without
// the key.
func configGate(data []byte) (command string, none bool, err error) {
	var keys map[string]any
	if err := json.Unmarshal(data, &keys); err != nil {
		return "", false, fmt.Errorf("it is not a JSON object: %w", err)
	}
	if keys == nil {
		return "", false, errors.New("it is not a JSON object")
	}
	switch gate := keys["gate"].(type) {
	case nil:
		return "", false, nil
	case string:
		return strings.TrimSpace(gate), false, nil
	case bool:
		if !gate {
			return "", true, nil
		}
	}
	return "", false, errors.New("its key gate is neither a command nor false")
}

// gateKey compares the gate of the settings file of the base with the one
// AGENTS.md names. A repository without the file has no line: the file is a
// convention of GravionLabs, and partition runs for others too.
func (l *repositoryList) gateKey(head, headWhy string, agents []byte, agentsWhy string) {
	const name = configFile + " has the gate AGENTS.md names"
	const doSame = "name the same command as gate in " + configFile + " and in a line of AGENTS.md with the word gate"
	line := func(state, reason, do string) { l.line(false, name, state, reason, do, docAgentFile) }
	if headWhy != "" {
		line(CheckUnknown, headWhy, "first get the base readable")
		return
	}
	data, err := l.GitHub.File(l.ctx, l.Repo.Repo, configFile, head)
	switch {
	case errors.Is(err, github.ErrNotFound):
		return
	case err != nil:
		line(CheckUnknown, err.Error(), doRetry)
		return
	}
	command, none, err := configGate(data)
	switch {
	case err != nil:
		line(CheckUnknown, configFile+" was not parsed: "+err.Error(),
			"make "+configFile+" a JSON object whose gate is a command or false")
	case none:
		line(CheckYes, "", "")
	case command == "":
		line(CheckNo, configFile+" has no gate",
			"add the key gate to "+configFile+": the command AGENTS.md names as gate, or false for none")
	case agentsWhy != "":
		line(CheckUnknown, "AGENTS.md was not read: "+agentsWhy, "first get AGENTS.md readable")
	case slices.Contains(gates(agents), command):
		line(CheckYes, "", "")
	case namesGate(agents):
		line(CheckNo, fmt.Sprintf("no line of AGENTS.md with the word gate names %q, the gate of %s", command, configFile), doSame)
	default:
		line(CheckNo, fmt.Sprintf("AGENTS.md names no gate, and %s has %q", configFile, command), doSame)
	}
}

// agents checks AGENTS.md and returns it, nil when there is none, or why it
// was not read.
func (l *repositoryList) agents(head, why string) ([]byte, string) {
	const file = "AGENTS.md is at the root of the base"
	const gate = "AGENTS.md names a gate"
	const doWrite = "add AGENTS.md to the root of the base"
	const doGate = "name the gate in a line of AGENTS.md: the word gate and the command in backticks"
	var data []byte
	if why == "" {
		var err error
		data, err = l.GitHub.File(l.ctx, l.Repo.Repo, "AGENTS.md", head)
		switch {
		case errors.Is(err, github.ErrNotFound):
			l.line(false, file, CheckNo, "the base has no AGENTS.md", doWrite, docAgentFile)
			l.line(false, gate, CheckUnknown, "there is no AGENTS.md", doGate, docAgentFile)
			return nil, ""
		case err != nil:
			why = err.Error()
		}
	}
	if why != "" {
		l.line(false, file, CheckUnknown, why, "first get the base readable", docAgentFile)
		l.line(false, gate, CheckUnknown, why, "first get the base readable", docAgentFile)
		return nil, why
	}
	l.line(false, file, CheckYes, "", "", "")
	if namesGate(data) {
		l.line(false, gate, CheckYes, "", "", "")
	} else {
		l.line(false, gate, CheckUnknown, "no line holds the word gate and a code span", doGate, docAgentFile)
	}
	return data, ""
}

// train reports whether a policy of the repository merges through a train.
func (l *repositoryList) train() bool {
	return l.Settings != nil && l.Settings.MergesByTrain(l.Repo.Repo)
}

// trainCI checks that CI runs for the branches of trains, which merge: train
// needs: without it the dispatcher merges nothing of the repository.
func (l *repositoryList) trainCI(head, headWhy string) {
	if !l.train() {
		return
	}
	const name = "CI runs on a push to partition/train/**"
	const doc = "flow.md#merge-train"
	if why := l.without("contents"); why != "" {
		l.line(true, name, CheckUnknown, why, "first give the app access", doc)
		return
	}
	if head == "" {
		l.line(true, name, CheckUnknown, headWhy, "first get the base branch readable", doc)
		return
	}
	runs, err := l.GitHub.TrainCI(l.ctx, l.Repo.Repo, l.Repo.Base)
	switch {
	case err != nil:
		l.line(true, name, CheckUnknown, err.Error(), doRetry, doc)
	case !runs:
		l.line(true, name, CheckNo, "no workflow of "+l.Repo.Base+" runs on a push to partition/train/**, so merge: train is refused",
			"add the push of partition/train/** to the CI of the repository, or set merge: direct", doc)
	default:
		l.line(true, name, CheckYes, "", "", "")
	}
}
