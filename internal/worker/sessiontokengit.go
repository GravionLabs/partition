package worker

// Where git connects with the token of a job. A login in the URL and the one of
// ~/.netrc go before every credential helper, so each URL of the host is
// rewritten to one with the user of the token: netrc then gives no other login,
// and no rewrite of the person to a URL with a login applies. Of equally long
// rewrites git takes the one it reads first, so they are in a file that stands
// for the system config, before the config of the person.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// rewrite has git use the URL to for one that starts with from.
type rewrite struct{ to, from string }

// rewritesFor are the rewrites of a job for repo. theirs are the URLs the
// config of the person rewrites: each of the host gets a rewrite of its own, as
// a longer one of the person would go before that of the host.
func rewritesFor(host, repo string, theirs []string) []rewrite {
	base := "https://" + host + "/"
	named := "https://" + tokenUser + "@" + host + "/"
	scp, ssh := "git@"+host+":", "ssh://git@"+host+"/"
	all := []rewrite{
		{named + repo, base + repo}, {named + repo, scp + repo}, {named + repo, ssh + repo},
		{named, base}, {named, scp}, {named, ssh},
	}
	for _, from := range theirs {
		for _, prefix := range []string{base, named, scp, ssh, "http://" + host + "/"} {
			if path, ok := strings.CutPrefix(from, prefix); ok {
				all = append(all, rewrite{named + path, from})
			}
		}
	}
	return all
}

// readGitConfig takes from git what the file of c needs: where the system
// config is, and which URLs the person rewrites.
func (r *repositories) readGitConfig(c *credential) error {
	ctx := context.Background()
	path, err := toolWith(ctx, r.timeout, c.dir, os.Environ(), r.git, "var", "GIT_CONFIG_SYSTEM")
	if err != nil {
		// Git before 2.42 does not name it.
		path = "/etc/gitconfig"
	}
	c.systemFile = path
	out, err := toolWith(ctx, r.timeout, c.dir, os.Environ(), r.git,
		"config", "--includes", "-z", "--get-regexp", `^url\..*\.(push)?insteadof$`)
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		// The error would name the URLs, which can hold a password.
		return errors.New("the URL rewrites of the git config could not be read")
	}
	var theirs []string
	for entry := range strings.SplitSeq(out, "\x00") {
		if _, from, ok := strings.Cut(entry, "\n"); ok && !strings.Contains(from, "\n") {
			theirs = append(theirs, from)
		}
	}
	c.rewrites = rewritesFor(c.host, c.repo, theirs)
	return nil
}

// quoteConfig quotes a value or a subsection for a config file of git.
func quoteConfig(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// systemConfig writes the file with the rewrites, which then includes the
// system config the command would read else, and returns the variables that
// name it.
func (c *credential) systemConfig(system, noSystem string) []string {
	var content strings.Builder
	for _, w := range c.rewrites {
		fmt.Fprintf(&content, "[url %s]\n\tinsteadOf = %s\n\tpushInsteadOf = %s\n",
			quoteConfig(w.to), quoteConfig(w.from), quoteConfig(w.from))
	}
	if noSystem == "" || noSystem == "0" || strings.EqualFold(noSystem, "false") {
		fmt.Fprintf(&content, "[include]\n\tpath = %s\n", quoteConfig(system))
	}
	// One file for each content, as the worker and the session read another
	// system config.
	name := fmt.Sprintf("gitconfig-%x", sha256.Sum256([]byte(content.String())))
	env := []string{"GIT_CONFIG_SYSTEM=" + filepath.Join(c.dir, name), "GIT_CONFIG_NOSYSTEM=0"}
	if err := writeSecret(c.dir, name, content.String()); err != nil {
		// Without the file git would take the logins of the person: it gets no
		// transport instead.
		env = append(env, "GIT_ALLOW_PROTOCOL=none")
	}
	return env
}
