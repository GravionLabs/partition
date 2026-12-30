package worker

// Where git connects with the token of a job. A login in the URL and the one of
// ~/.netrc go before every credential helper, so each URL of the host is
// rewritten to one with the user of the token: no rewrite of the person to a URL
// with a login applies, and netrc gives no other login. The curl of macOS takes
// its password all the same, so git also sends the token with the first request
// (http.proactiveAuth in sessiontoken.go), which git before 2.46 does not know. Of equally long
// rewrites git takes the one it reads first, so they are in a file that stands
// for the system config, before the config of the person.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// rewrite has git use the URL to for one that starts with from.
type rewrite struct{ to, from string }

// rewritesFor are the rewrites of a job for repo. logins are the ones ~/.netrc
// has for the host, which it gives to a URL that names one. theirs are the URLs
// the config of the person rewrites: each of the host gets a rewrite of its own,
// as a longer one of the person would go before that of the host.
func rewritesFor(host, repo string, logins, theirs []string) []rewrite {
	named := "https://" + tokenUser + "@" + host + "/"
	var prefixes []string
	for _, host := range spellings(host) {
		prefixes = append(prefixes,
			"https://"+host+"/", "https://"+tokenUser+"@"+host+"/", "http://"+host+"/",
			"git@"+host+":", "ssh://git@"+host+"/")
		for _, login := range logins {
			// A URL can hold a login as it is or encoded.
			for _, user := range slices.Compact([]string{login, url.User(login).String()}) {
				prefixes = append(prefixes, "https://"+user+"@"+host+"/", "http://"+user+"@"+host+"/")
			}
		}
	}
	var all []rewrite
	for _, prefix := range prefixes {
		all = append(all, rewrite{named + repo, prefix + repo}, rewrite{named, prefix})
	}
	for _, from := range theirs {
		for _, prefix := range prefixes {
			if path, ok := strings.CutPrefix(from, prefix); ok {
				all = append(all, rewrite{named + path, from})
			}
		}
	}
	return all
}

// spellings are the ways a URL usually spells host. Git compares the start of a
// URL by its exact text, but curl finds the machine of ~/.netrc in any case.
func spellings(host string) []string {
	all := []string{host}
	const github = "github.com"
	lower := strings.ToLower(host)
	others := []string{lower}
	if port, ok := strings.CutPrefix(lower, github); ok && (port == "" || port[0] == ':') {
		others = append(others, "GitHub.com"+port)
	}
	for _, other := range others {
		if !slices.Contains(all, other) {
			all = append(all, other)
		}
	}
	return all
}

// netrcLogins are the logins ~/.netrc has for host, or for every host.
func netrcLogins(host string) []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	var logins []string
	// Git for Windows also reads _netrc.
	for _, name := range []string{".netrc", "_netrc"} {
		// What cannot be read here gives git no login either.
		content, err := os.ReadFile(filepath.Join(home, name))
		if err != nil {
			continue
		}
		for _, login := range loginsIn(netrcWords(string(content)), host) {
			if !slices.Contains(logins, login) {
				logins = append(logins, login)
			}
		}
	}
	return logins
}

// loginsIn are the logins the words of a netrc file have for host.
func loginsIn(words []string, host string) []string {
	var logins []string
	applies := false
	for i := 0; i < len(words); i++ {
		keyword := strings.ToLower(words[i])
		switch keyword {
		case "default":
			applies = true
		case "machine", "login", "password", "account":
			i++
			if i == len(words) {
				return logins
			}
			if keyword == "machine" {
				applies = strings.EqualFold(words[i], host)
			}
			if keyword == "login" && applies {
				logins = append(logins, words[i])
			}
		}
	}
	return logins
}

// netrcWords splits a netrc file as curl does: without the lines that start
// with # and the macros, which end at an empty line.
func netrcWords(content string) []string {
	var words []string
	macro := false
	for line := range strings.Lines(content) {
		line = strings.TrimSpace(line)
		if line == "" {
			macro = false
		}
		if macro || strings.HasPrefix(line, "#") {
			continue
		}
		for line != "" {
			var word string
			word, line = netrcWord(line)
			if strings.EqualFold(word, "macdef") {
				macro = true
				break
			}
			words = append(words, word)
			line = strings.TrimSpace(line)
		}
	}
	return words
}

// netrcWord takes the first word of a line. One in double quotes can hold
// spaces, and a backslash there escapes the next character.
func netrcWord(line string) (word, rest string) {
	if line[0] != '"' {
		end := strings.IndexAny(line, " \t")
		if end < 0 {
			return line, ""
		}
		return line[:end], line[end:]
	}
	var b strings.Builder
	for i := 1; i < len(line); i++ {
		switch line[i] {
		case '"':
			return b.String(), line[i+1:]
		case '\\':
			if i++; i < len(line) {
				b.WriteString(netrcEscapes.Replace(line[i-1 : i+1]))
			}
		default:
			b.WriteByte(line[i])
		}
	}
	return b.String(), ""
}

// netrcEscapes are the escapes of curl; any other character stands for itself.
var netrcEscapes = strings.NewReplacer(`\n`, "\n", `\r`, "\r", `\t`, "\t", `\\`, `\`, `\`, "")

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
	c.rewrites = rewritesFor(c.host, c.repo, netrcLogins(c.host), theirs)
	return nil
}

// quoteConfig quotes a value or a subsection for a config file of git.
func quoteConfig(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s) + `"`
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
