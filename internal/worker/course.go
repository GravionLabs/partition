package worker

import (
	"encoding/json"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/protocol"
)

// The course of a session is what it said and did (docs/worker.md). It goes to
// the log viewer only, filtered and shortened: never to the dispatcher, the
// event log or GitHub. Prompts, thinking and contents of files are not sent.

const (
	textLimit   = 4000
	resultLimit = 1000
	nameLimit   = 100
	notSent     = "[not sent]"
)

// course sends the lines of one session. A nil course sends nothing.
type course struct {
	log    *slog.Logger
	filter *logs.Filter
	// calls are the tool calls seen, by their id.
	calls map[string]toolCall
	// last is the text the harness ended with.
	last string
}

type toolCall struct {
	name string
	// quiet says that the output may be the content of a file.
	quiet bool
}

// course returns the course of the session of a job, or nil when it is not to
// be sent.
func (w *Worker) course(job protocol.Job) *course {
	if w.config.SessionLogs == "off" ||
		slices.ContainsFunc(w.config.SessionLogsExcept, func(r string) bool { return strings.EqualFold(r, job.Session.Repo) }) {
		return nil
	}
	log, filter, ok := logs.Session(w.jobLog(job), append(environmentSecrets(os.Environ()), w.client.token)...)
	if !ok {
		return nil
	}
	return &course{log: log, filter: filter, calls: map[string]toolCall{}}
}

// environmentSecrets are the values of the variables whose names say that they
// hold a secret.
func environmentSecrets(environ []string) []string {
	var out []string
	for _, v := range environ {
		name, value, _ := strings.Cut(v, "=")
		name = strings.ToUpper(name)
		for _, word := range []string{"TOKEN", "KEY", "SECRET", "PASSWORD"} {
			if strings.Contains(name, word) {
				out = append(out, value)
				break
			}
		}
	}
	return out
}

// read sends what a line of stream-json holds. A line that cannot be read is
// dropped.
func (c *course) read(line []byte) {
	if c == nil {
		return
	}
	var msg struct {
		Type    string `json:"type"`
		Result  string `json:"result"`
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &msg) != nil {
		return
	}
	if msg.Type == "result" {
		c.last = msg.Result
		return
	}
	if msg.Type != "assistant" && msg.Type != "user" {
		return
	}
	var blocks []struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Input     map[string]any  `json:"input"`
		ToolUseID string          `json:"tool_use_id"`
		IsError   bool            `json:"is_error"`
		Content   json.RawMessage `json:"content"`
	}
	// A prompt is a string or a text of the user; neither is sent.
	if json.Unmarshal(msg.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		switch {
		case msg.Type == "assistant" && b.Type == "text" && b.Text != "":
			c.log.Info("session text", "text", c.filter.Cut(b.Text, textLimit))
		case msg.Type == "assistant" && b.Type == "tool_use" && b.Name != "":
			call := toolCall{name: c.filter.Cut(b.Name, nameLimit), quiet: showsFiles(b.Name, b.Input)}
			c.calls[b.ID] = call
			c.log.Info("session tool call", "tool", call.name, "call", b.ID, "input", c.input(b.Name, b.Input))
		case msg.Type == "user" && b.Type == "tool_result":
			call, known := c.calls[b.ToolUseID]
			output := notSent
			if known && !call.quiet {
				output = c.filter.Cut(resultText(b.Content), resultLimit)
			}
			c.log.Info("session tool result", "tool", call.name, "call", b.ToolUseID, "failed", b.IsError, "output", output)
		}
	}
}

// end sends how the session ended.
func (c *course) end(e ending) {
	if c == nil {
		return
	}
	c.log.Info("session end", "outcome", string(e.outcome),
		"summary", c.filter.Cut(e.summary, textLimit), "text", c.filter.Cut(c.last, textLimit))
}

// resultText is the text of the content of a tool result: a string, or blocks
// of which only the texts count.
func resultText(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	var texts []string
	for _, b := range blocks {
		if b.Type == "text" {
			texts = append(texts, b.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// fileTools read or write one file: of their input only the path is sent.
var fileTools = []string{"Read", "Write", "Edit", "MultiEdit", "NotebookRead", "NotebookEdit"}

// taskOutputTools fetch what a command in the background or a subagent wrote.
// Their call does not say which command that was, so nothing of it is sent.
var taskOutputTools = []string{"TaskOutput", "BashOutput", "AgentOutputTool"}

var pathKeys = []string{"file_path", "notebook_path", "path"}

// showsFiles reports whether the output of a call may be the content of a file.
func showsFiles(tool string, input map[string]any) bool {
	switch {
	case slices.Contains(fileTools, tool), slices.Contains(taskOutputTools, tool), tool == "ReadMcpResourceTool":
		return true
	case tool == "Grep":
		return input["output_mode"] == "content"
	case tool == "Bash":
		command, _ := input["command"].(string)
		return printsFiles(command)
	case strings.HasPrefix(tool, "mcp__"):
		name := strings.ToLower(tool)
		return strings.Contains(name, "file") || strings.Contains(name, "read")
	}
	return false
}

// input is the input of a tool call as it is sent.
func (c *course) input(tool string, input map[string]any) string {
	if slices.Contains(fileTools, tool) {
		paths := map[string]any{}
		for _, key := range pathKeys {
			if path, ok := input[key].(string); ok {
				paths[key] = path
			}
		}
		input = paths
	}
	data, err := json.Marshal(c.clean(input))
	if err != nil {
		return notSent
	}
	return c.filter.Cut(string(data), textLimit)
}

var secretHeader = regexp.MustCompile(`(?i)authorization|x-seq-apikey|x-api-key`)

// clean filters every string of a value before it is encoded, which would hide
// line breaks and quotes from the filter, and leaves out prompts and contents.
func (c *course) clean(v any) any {
	switch v := v.(type) {
	case string:
		return c.filter.Cut(heredocsLeftOut(v), textLimit)
	case []any:
		out := make([]any, len(v))
		for i, inner := range v {
			out[i] = c.clean(inner)
		}
		return out
	case map[string]any:
		file := slices.ContainsFunc(append(pathKeys, "file", "filename"), func(k string) bool { _, ok := v[k]; return ok })
		out := map[string]any{}
		for key, inner := range v {
			switch {
			case key == "prompt", file && slices.Contains([]string{"content", "contents", "file_text", "old_string", "new_string", "new_source", "edits"}, key):
				inner = notSent
			case secretHeader.MatchString(key):
				inner = "[redacted]"
			default:
				if command, ok := inner.(string); ok && key == "command" {
					inner = writtenLeftOut(heredocsLeftOut(command))
				}
				inner = c.clean(inner)
			}
			out[c.filter.Cut(key, nameLimit)] = inner
		}
		return out
	}
	return v
}

// heredocStart is the operator of a here-document; its delimiter follows.
var heredocStart = regexp.MustCompile(`(?:^|[^<])<<(-?)[ \t]*`)

// delimiter is the word that ends a here-document.
type delimiter struct {
	word string
	// tabs says that leading tabs of the lines are removed (<<-), quoted that
	// the text is taken as it is: otherwise a backslash continues a line.
	tabs, quoted bool
}

// delimiterWord reads the word at the start of s as the shell does, without its
// quotes and backslashes, and says whether it had any. A quote that does not end
// ends the word: it closes a string around the command.
func delimiterWord(s string) (word string, quoted, ok bool) {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case strings.IndexByte(" \t;&|<>()`", c) >= 0:
			return out.String(), quoted, quoted || out.Len() > 0
		case c == '$' && i+1 < len(s) && (s[i+1] == '\'' || s[i+1] == '"'):
			// $'EOF' and $"EOF" are quoted words.
		case c == '\'' || c == '"':
			end := strings.IndexByte(s[i+1:], c)
			if end < 0 {
				return out.String(), quoted, quoted || out.Len() > 0
			}
			out.WriteString(s[i+1 : i+1+end])
			quoted = true
			i += end + 1
		case c == '\\' && i+1 < len(s):
			i++
			out.WriteByte(s[i])
			quoted = true
		default:
			out.WriteByte(c)
		}
	}
	return out.String(), quoted, quoted || out.Len() > 0
}

// arithmetic is an expression of the shell, where << is a shift.
var arithmetic = regexp.MustCompile("\\(\\([^\"'`]*?\\)\\)")

// heredocsLeftOut removes the text of the here-documents of a command: it is
// most often the content of a file.
func heredocsLeftOut(command string) string {
	left, _, _ := cutHeredocs(command)
	return left
}

// heredoc is the text of a here-document. In one with a quoted delimiter the
// shell expands nothing.
type heredoc struct {
	lines  []string
	quoted bool
}

// cutHeredocs is heredocsLeftOut, returns what it removed and says whether every
// here-document ends. If not, what was removed may be commands: the << was none
// of a here-document.
func cutHeredocs(command string) (left string, texts []heredoc, ended bool) {
	if !strings.Contains(command, "<<") {
		return command, nil, true
	}
	var out []string
	var open []delimiter // of the here-documents, in order
	joined := ""         // the lines before this one that a backslash continues
	for _, line := range strings.Split(command, "\n") {
		if len(open) > 0 {
			d, text := open[0], line
			if d.tabs && joined == "" {
				text = strings.TrimLeft(text, "\t")
			}
			stripped := text
			text = joined + text
			joined = ""
			switch {
			case !d.quoted && (len(text)-len(strings.TrimRight(text, `\`)))%2 == 1:
				joined = text[:len(text)-1]
			case text == d.word:
				open = open[1:]
				out = append(out, line)
				continue
			}
			// The open ones are the last of texts.
			t := &texts[len(texts)-len(open)]
			t.lines = append(t.lines, stripped)
			if out[len(out)-1] != notSent {
				out = append(out, notSent)
			}
			continue
		}
		out = append(out, line)
		// A comment opens no here-document.
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		code := arithmetic.ReplaceAllString(line, " ")
		for _, m := range heredocStart.FindAllStringSubmatchIndex(code, -1) {
			if word, quoted, ok := delimiterWord(code[m[1]:]); ok {
				open = append(open, delimiter{word: word, tabs: m[3] > m[2], quoted: quoted})
				texts = append(texts, heredoc{quoted: quoted})
			}
		}
	}
	return strings.Join(out, "\n"), texts, len(open) == 0
}

// closers end a group of commands whose output may be redirected as a whole.
var closers = []string{"}", "done", "fi", "esac"}

// writtenLeftOut removes from a command what it writes to files itself: the
// arguments of echo and printf and the here-strings whose output goes to a file
// by a redirection or tee, also at the end of a pipe. When in doubt it removes
// too much.
func writtenLeftOut(command string) string {
	commands := shellCommands(command)
	var left [][2]int
	written, group := false, false
	for i := len(commands) - 1; i >= 0; i-- {
		c := commands[i]
		piped := i+1 < len(commands) && commands[i+1].piped
		written = c.writes || piped && written ||
			slices.ContainsFunc(c.words, func(w string) bool { return base(w) == "tee" })
		// The commands of a group stand before its end.
		if written && (c.closes || len(c.words) > 0 && slices.Contains(closers, c.words[0])) {
			group = true
		}
		// After a substitution stands the rest of the arguments of a command.
		writer := written && c.closes
		runs := hasRunner(c)
		for j, word := range c.words {
			if writer || (written || group) && slices.Contains(c.hereStrings, j) || runs && len(word) < len(command) && writtenLeftOut(word) != word {
				left = append(left, c.spans[j])
			}
			if (written || group) && slices.Contains([]string{"echo", "printf", "print"}, base(word)) {
				writer = true
			}
		}
	}
	if len(left) == 0 {
		return command
	}
	slices.SortFunc(left, func(a, b [2]int) int { return a[0] - b[0] })
	var out strings.Builder
	done := 0
	for i, span := range left {
		between := command[done:span[0]]
		if i == 0 || strings.Trim(between, " \t\\\n") != "" {
			out.WriteString(between + notSent)
		}
		done = span[1]
	}
	return out.String() + command[done:]
}

// printers print the files they are given. The value is how many of their
// operands are not files, such as the pattern of grep.
var printers = map[string]int{
	"cat": 0, "tac": 0, "head": 0, "tail": 0, "less": 0, "more": 0, "nl": 0, "bat": 0, "xxd": 0, "od": 0,
	"hexdump": 0, "strings": 0, "base64": 0, "cut": 0, "sort": 0, "uniq": 0, "diff": 0,
	"grep": 1, "egrep": 1, "fgrep": 1, "rg": 1, "sed": 1, "awk": 1, "jq": 1, "yq": 1,
}

var shortFlags = regexp.MustCompile(`^-[A-Za-z]+$`)

// numberFlags are the flags of a printer whose value is a number. Every other
// number is an operand, such as the script of sed or the pattern of grep.
var numberFlags = map[string][]string{
	"head": {"-n", "-c", "--lines", "--bytes"}, "tail": {"-n", "-c", "-s", "--lines", "--bytes", "--pid"},
	"grep": {"-A", "-B", "-C", "-m", "--after-context", "--before-context", "--context", "--max-count"},
	"rg":   {"-A", "-B", "-C", "-m", "-M", "-d", "-j", "--after-context", "--before-context", "--context", "--max-count", "--max-columns", "--max-depth", "--threads"},
	"sed":  {"-l"}, "jq": {"--indent"}, "yq": {"-I", "--indent"}, "diff": {"-U", "-C"},
	"cut": {"-b", "-c", "-f"}, "od": {"-j", "-N", "-w"}, "hexdump": {"-n", "-s"}, "base64": {"-w"},
	"xxd": {"-c", "-g", "-l", "-s", "-o", "-n", "-k"}, "nl": {"-w", "-i", "-v"},
	"sort": {"-k", "-S"}, "uniq": {"-f", "-s", "-w"},
}

func init() {
	for _, name := range []string{"egrep", "fgrep"} {
		numberFlags[name], patternFlags[name] = numberFlags["grep"], patternFlags["grep"]
	}
}

// patternFlags are the flags of a printer that give its pattern or script:
// every operand is then a file.
var patternFlags = map[string][]string{
	"grep": {"-e", "-f", "--regexp", "--file"}, "rg": {"-e", "-f", "--regexp", "--file"},
	"sed": {"-e", "-f", "--expression", "--file"}, "awk": {"-e", "-f", "--source", "--file"},
	"jq": {"-f", "--from-file"}, "yq": {"-f", "--from-file", "--expression"},
}

// givesPattern reports whether a flag of a printer gives its pattern or script,
// and whether that is the next argument. before are the short flags written
// together with it that stand before it.
func givesPattern(printer, flag string) (gives, next bool, before string) {
	flags := patternFlags[printer]
	if strings.HasPrefix(flag, "--") {
		name, _, value := strings.Cut(flag, "=")
		// A long flag may be abbreviated.
		gives = len(name) >= len("--reg") && slices.ContainsFunc(flags, func(f string) bool { return strings.HasPrefix(f, name) })
		return gives, gives && !value, ""
	}
	for i := 1; i < len(flag); i++ {
		if slices.Contains(flags, "-"+flag[i:i+1]) {
			return true, i == len(flag)-1, flag[:i]
		}
	}
	return false, false, flag
}

// takesNumber reports whether a flag of a printer is followed by a number. Of
// flags written together the last one counts.
func takesNumber(printer, flag string) bool {
	if shortFlags.MatchString(flag) {
		flag = "-" + flag[len(flag)-1:]
	}
	return slices.Contains(numberFlags[printer], flag)
}

var number = regexp.MustCompile(`^[+-]?\d+[a-zA-Z]?$`)

// runners run a command that is among their arguments.
var runners = []string{"xargs", "timeout", "bash", "sh", "zsh", "dash", "eval", "nice", "stdbuf", "parallel", "watch", "ssh", "su"}

// gitPrints reports whether git prints contents with these arguments.
func gitPrints(args []string) bool {
	// -u is another flag of push, add and status.
	log := slices.ContainsFunc(args, func(a string) bool { return slices.Contains([]string{"log", "reflog", "whatchanged"}, a) })
	return slices.ContainsFunc(args, func(a string) bool {
		return slices.Contains([]string{"diff", "show", "blame", "cat-file", "grep", "-p", "--cc"}, a) ||
			strings.HasPrefix(a, "--patch") ||
			log && (a == "-u" || strings.HasPrefix(a, "-L") || strings.HasPrefix(a, "-U") || strings.HasPrefix(a, "--unified"))
	})
}

// substitution starts a command within another, also between double quotes.
var substitution = regexp.MustCompile("\\$\\(|`")

// The guess runs in the reader of the harness output, so its work is bounded: a
// command beyond these counts as printing files. Every substitution reads the
// rest of its line, and every script in a here-document is read again.
const (
	maxCommand       = 64 << 10
	maxSubstitutions = 100
	maxScriptDepth   = 3
)

// printsFiles guesses whether a shell command prints the content of a file.
func printsFiles(command string) bool {
	return scriptPrints(command, 0)
}

// scriptPrints is printsFiles of a script that stands in depth here-documents.
func scriptPrints(script string, depth int) bool {
	if len(script) > maxCommand || depth > maxScriptDepth {
		return true
	}
	left, texts, ended := cutHeredocs(script)
	if !ended || commandPrints(left) || substitutionPrints(left) {
		return true
	}
	// The text of a here-document may be the script of a shell, also through a
	// pipe or a group of commands.
	run := len(texts) > 0 && slices.ContainsFunc(shellCommands(left), hasRunner)
	for _, t := range texts {
		text := strings.Join(t.lines, "\n")
		if run && scriptPrints(text, depth+1) || !t.quoted && substitutionPrints(text) {
			return true
		}
	}
	return false
}

// substitutionPrints reports whether a substitution in s prints the content of a
// file.
func substitutionPrints(s string) bool {
	found := substitution.FindAllStringIndex(s, maxSubstitutions+1)
	if len(found) > maxSubstitutions {
		return true
	}
	for _, m := range found {
		rest := s[m[1]:]
		// The line of the substitution, with those that continue it.
		end := 0
		for {
			next := strings.IndexByte(rest[end:], '\n')
			if next < 0 {
				end = len(rest)
				break
			}
			end += next
			if end == 0 || rest[end-1] != '\\' {
				break
			}
			end++
		}
		inner := strings.ReplaceAll(rest[:end], "\\\n", "")
		// $(<file) is the content of the file.
		if strings.HasPrefix(strings.TrimSpace(inner), "<") || commandPrints(inner) {
			return true
		}
	}
	return false
}

// runsPrinter reports whether a word of the arguments of a runner names a
// command that prints contents.
func runsPrinter(args []string) bool {
	var words []string
	for _, a := range args {
		words = append(words, strings.FieldsFunc(a, func(r rune) bool { return strings.ContainsRune(" \t\n;|&()<>$`\"'=", r) })...)
	}
	if slices.ContainsFunc(words, func(w string) bool { return base(w) == "git" }) && gitPrints(words) {
		return true
	}
	if slices.ContainsFunc(words, func(w string) bool { return base(w) == "gh" }) && printsPullDiff(words) {
		return true
	}
	return slices.ContainsFunc(words, func(w string) bool {
		_, ok := printers[base(w)]
		return ok
	})
}

// hasRunner reports whether a word of a command names a runner.
func hasRunner(c shellCommand) bool {
	return slices.ContainsFunc(c.words, func(w string) bool { return slices.Contains(runners, base(w)) })
}

// printsPullDiff reports whether the arguments of gh are those of `gh pr diff`.
func printsPullDiff(args []string) bool {
	return slices.Contains(args, "pr") && slices.Contains(args, "diff")
}

// prefixes stand before a command: wrappers and words of the shell.
var prefixes = []string{"sudo", "env", "time", "nohup", "command", "exec", "then", "do", "else", "elif", "if", "while", "until", "{", "!"}

// readers read their input into variables, which another command may print.
var readers = []string{"read", "mapfile", "readarray"}

func commandPrints(command string) bool {
	for _, c := range shellCommands(command) {
		words := c.words
		// Variables and wrappers stand before the command.
		for len(words) > 0 && (strings.Contains(words[0], "=") || slices.Contains(prefixes, words[0])) {
			words = words[1:]
		}
		// The input of a group, or of the shell after exec, is that of any
		// command in it. The end of a subshell has no words.
		if c.input && (len(words) == 0 || slices.Contains(closers, words[0]) || slices.Contains(readers, words[0])) {
			return true
		}
		if len(words) == 0 {
			continue
		}
		name, args := base(words[0]), words[1:]
		// A flag here is that of a wrapper, and the command follows it.
		runs := slices.Contains(runners, name) || strings.HasPrefix(words[0], "-") ||
			name == "find" && slices.ContainsFunc(args, func(a string) bool {
				return slices.Contains([]string{"-exec", "-execdir", "-ok", "-okdir"}, a)
			})
		if runs {
			// An argument may be a whole script.
			if runsPrinter(args) || slices.ContainsFunc(args, commandPrints) {
				return true
			}
			continue
		}
		if name == "git" {
			if gitPrints(args) {
				return true
			}
			continue
		}
		if name == "gh" {
			if printsPullDiff(args) {
				return true
			}
			continue
		}
		skip, ok := printers[name]
		if !ok {
			continue
		}
		if c.input {
			return true
		}
		// An rg without files searches the directory unless it reads from a pipe.
		searches := name == "rg" && !c.piped
		operands, pattern := 0, false
		for i := 0; i < len(args); i++ {
			a := args[i]
			if a == "--" {
				operands += len(args) - i - 1
				break
			}
			if !strings.HasPrefix(a, "-") {
				if i == 0 || !number.MatchString(a) || !takesNumber(name, args[i-1]) {
					operands++
				}
				continue
			}
			gives, next, before := givesPattern(name, a)
			// The pattern of a search is followed by files, also none.
			if skip > 0 && (strings.ContainsAny(before, "rR") || strings.HasPrefix(a, "--") && strings.Contains(a, "recursive")) {
				return true
			}
			pattern = pattern || gives
			if next {
				i++
			}
		}
		if searches && (pattern || operands > 0) {
			return true
		}
		if pattern {
			skip = 0
		}
		if operands > skip {
			return true
		}
	}
	return false
}

func base(command string) string {
	return command[strings.LastIndexByte(command, '/')+1:]
}

// shellCommand is one command of a command line.
type shellCommand struct {
	// words are its words without its redirections, spans where they stand in
	// the line, and hereStrings the indexes of those that are here-strings.
	words       []string
	spans       [][2]int
	hereStrings []int
	// input says that a file or a process is redirected to it, writes that its
	// output may be redirected to a file.
	input, writes bool
	// piped says that it reads the output of the command before it.
	piped bool
	// closes says that it follows the end of a subshell or a substitution. It
	// may then be without words.
	closes bool
}

// toFile reports whether a redirection writes to a file.
func toFile(operator, target string) bool {
	if !strings.Contains(operator, ">") {
		return false
	}
	// A descriptor, as in 2>&1.
	if strings.HasSuffix(operator, "&") && strings.Trim(target, "0123456789-") == "" {
		return false
	}
	return !slices.Contains([]string{"/dev/null", "/dev/stdout", "/dev/stderr", "/dev/tty"}, target)
}

// shellCommands splits a shell command line into its commands, with regard to
// quotes, line continuations, comments and redirections.
func shellCommands(line string) []shellCommand {
	var commands []shellCommand
	var current shellCommand
	var word strings.Builder
	var quote rune
	// operator is the redirection operator being read, pending the one whose
	// target is the next word.
	var operator, pending string
	escaped, started, comment := false, false, false
	start := 0 // of the word
	begin := func(at int) {
		if !started {
			started, start = true, at
		}
	}
	endWord := func(end int) {
		if !started {
			return
		}
		// The word of a here-string is kept: it may be a command for a shell.
		if pending == "" || pending == "<<<" {
			if pending != "" {
				current.hereStrings = append(current.hereStrings, len(current.words))
			}
			current.words = append(current.words, word.String())
			current.spans = append(current.spans, [2]int{start, end})
		} else if toFile(pending, word.String()) {
			current.writes = true
		}
		pending = ""
		word.Reset()
		started = false
	}
	endOperator := func() {
		if operator == "" {
			return
		}
		if strings.Contains(operator, "<") && !strings.HasPrefix(operator, "<<") {
			current.input = true
		}
		pending, operator = operator, ""
	}
	endCommand := func(end int) {
		endWord(end)
		// The target may be a process.
		if strings.Contains(pending, ">") {
			current.writes = true
		}
		pending = ""
		// What is known of a command that has not begun stays: a line break may
		// follow a pipe.
		if len(current.words) > 0 || current.input || current.writes || current.closes {
			commands = append(commands, current)
			current = shellCommand{}
		}
	}
	for i, r := range line {
		if comment {
			if r == '\n' {
				comment = false
				endCommand(i)
			}
			continue
		}
		if escaped {
			escaped = false
			// A backslash at the end of a line continues it.
			if r != '\n' {
				begin(i - 1)
				word.WriteRune(r)
			}
			continue
		}
		if quote == 0 {
			redirects := r == '<' || r == '>' ||
				r == '&' && (operator != "" || strings.HasPrefix(line[i+1:], ">")) ||
				r == '|' && strings.HasSuffix(operator, ">") ||
				r == '-' && operator == "<<"
			if redirects {
				if operator == "" {
					// Digits before the operator name a file descriptor.
					if started && strings.Trim(word.String(), "0123456789") == "" {
						word.Reset()
						started = false
					}
					endWord(i)
				}
				operator += string(r)
				continue
			}
			endOperator()
		}
		switch {
		case r == '\\' && quote != '\'':
			escaped = true
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '"' || r == '\'':
			begin(i)
			quote = r
		case r == ' ' || r == '\t':
			endWord(i)
		case r == '#' && !started:
			comment = true
		case strings.ContainsRune("|;&\n()`", r):
			endCommand(i)
			switch r {
			case '|':
				current.piped = i == 0 || line[i-1] != '|'
			case ';':
				current.piped = false
			case ')', '`':
				current.closes = true
			}
		default:
			begin(i)
			word.WriteRune(r)
		}
	}
	endOperator()
	// The rest of a line with an open quote is not understood.
	if quote != 0 {
		current.writes = true
	}
	endCommand(len(line))
	return commands
}
