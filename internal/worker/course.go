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

var pathKeys = []string{"file_path", "notebook_path", "path"}

// showsFiles reports whether the output of a call may be the content of a file.
func showsFiles(tool string, input map[string]any) bool {
	switch {
	case slices.Contains(fileTools, tool), tool == "ReadMcpResourceTool":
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
				inner = c.clean(inner)
			}
			out[c.filter.Cut(key, nameLimit)] = inner
		}
		return out
	}
	return v
}

var heredoc = regexp.MustCompile(`(?:^|[^<])<<-?\s*\\?["']?([A-Za-z_]\w*)`)

// heredocsLeftOut removes the text of the here-documents of a command: it is
// most often the content of a file.
func heredocsLeftOut(command string) string {
	if !strings.Contains(command, "<<") {
		return command
	}
	var out []string
	var open []string // the words that end the here-documents, in order
	for _, line := range strings.Split(command, "\n") {
		if len(open) > 0 {
			if strings.TrimSpace(line) == open[0] {
				open = open[1:]
				out = append(out, line)
			} else if out[len(out)-1] != notSent {
				out = append(out, notSent)
			}
			continue
		}
		out = append(out, line)
		for _, m := range heredoc.FindAllStringSubmatch(line, -1) {
			open = append(open, m[1])
		}
	}
	return strings.Join(out, "\n")
}

// printers print the files they are given. The value is how many of their
// operands are not files, such as the pattern of grep.
var printers = map[string]int{
	"cat": 0, "tac": 0, "head": 0, "tail": 0, "less": 0, "more": 0, "nl": 0, "bat": 0, "xxd": 0, "od": 0,
	"hexdump": 0, "strings": 0, "base64": 0, "cut": 0, "sort": 0, "uniq": 0, "diff": 0,
	"grep": 1, "egrep": 1, "fgrep": 1, "rg": 1, "sed": 1, "awk": 1, "jq": 1, "yq": 1,
}

var shortFlags = regexp.MustCompile(`^-[A-Za-z]+$`)

var number = regexp.MustCompile(`^[+-]?\d+[a-zA-Z]?$`)

// runners run a command that is among their arguments.
var runners = []string{"xargs", "timeout", "bash", "sh", "zsh", "dash", "eval", "nice", "stdbuf", "parallel", "watch", "ssh", "su"}

// gitPrints are the arguments with which git prints contents.
var gitPrints = []string{"diff", "show", "blame", "cat-file", "grep", "-p", "--patch"}

// substitution starts a command within another, also between double quotes.
var substitution = regexp.MustCompile("\\$\\(|`")

// printsFiles guesses whether a shell command prints the content of a file.
func printsFiles(command string) bool {
	command = heredocsLeftOut(command)
	if commandPrints(command) {
		return true
	}
	for _, m := range substitution.FindAllStringIndex(command, -1) {
		inner, _, _ := strings.Cut(command[m[1]:], "\n")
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
	git := slices.ContainsFunc(words, func(w string) bool { return base(w) == "git" })
	return slices.ContainsFunc(words, func(w string) bool {
		_, ok := printers[base(w)]
		return ok || git && slices.Contains(gitPrints, w)
	})
}

func commandPrints(command string) bool {
	for _, words := range shellCommands(command) {
		// Variables and wrappers stand before the command.
		for len(words) > 0 && (strings.Contains(words[0], "=") || slices.Contains([]string{"sudo", "env", "time", "nohup", "command", "then", "do", "else"}, words[0])) {
			words = words[1:]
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
			if runsPrinter(args) {
				return true
			}
			continue
		}
		if name == "git" {
			if slices.ContainsFunc(args, func(a string) bool { return slices.Contains(gitPrints, a) }) {
				return true
			}
			continue
		}
		skip, ok := printers[name]
		if !ok {
			continue
		}
		operands, redirected := 0, false
		for i, a := range args {
			switch {
			case strings.HasPrefix(a, "<<"):
				// A here-document, its text is in the command itself.
			case strings.HasPrefix(a, "<"):
				return true
			case strings.HasPrefix(a, ">"), strings.HasPrefix(a, "2>"), strings.HasPrefix(a, "1>"):
				redirected = true
			case redirected:
				redirected = strings.HasSuffix(args[i-1], ">")
			case a == "--recursive", shortFlags.MatchString(a) && strings.ContainsAny(a, "rR"):
				// The pattern of a search is followed by files, also none.
				if skip > 0 {
					return true
				}
			case strings.HasPrefix(a, "-"), number.MatchString(a):
			default:
				operands++
			}
		}
		if operands > skip || (name == "rg" && operands > 0 && !strings.Contains(command, "|")) {
			return true
		}
	}
	return false
}

func base(command string) string {
	return command[strings.LastIndexByte(command, '/')+1:]
}

// shellCommands splits a shell command line into its commands and their words,
// with regard to quotes.
func shellCommands(line string) [][]string {
	var commands [][]string
	var words []string
	var word strings.Builder
	var quote rune
	escaped, started := false, false
	endWord := func() {
		if started {
			words = append(words, word.String())
			word.Reset()
			started = false
		}
	}
	endCommand := func() {
		endWord()
		if len(words) > 0 {
			commands = append(commands, words)
			words = nil
		}
	}
	for _, r := range line {
		switch {
		case escaped:
			word.WriteRune(r)
			escaped, started = false, true
		case r == '\\' && quote != '\'':
			escaped = true
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '"' || r == '\'':
			quote, started = r, true
		case r == ' ' || r == '\t':
			endWord()
		case r == '&' && strings.HasSuffix(word.String(), ">"):
			word.WriteRune(r)
		case strings.ContainsRune("|;&\n()`", r):
			endCommand()
		default:
			word.WriteRune(r)
			started = true
		}
	}
	endCommand()
	return commands
}
