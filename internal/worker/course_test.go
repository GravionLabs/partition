package worker

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/logs/logstest"
)

// courseLines is the stream-json of a session that handles secrets and files.
func courseLines(t *testing.T) string {
	t.Helper()
	var lines []string
	add := func(kind string, blocks ...map[string]any) {
		data, err := json.Marshal(map[string]any{"type": kind, "message": map[string]any{"content": blocks}})
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(data))
	}
	text := func(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
	use := func(id, name string, input map[string]any) map[string]any {
		return map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}
	}
	result := func(id string, failed bool, content any) map[string]any {
		return map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": failed, "content": content}
	}
	add("user", text("THE-PROMPT"))
	add("assistant",
		map[string]any{"type": "thinking", "thinking": "THE-THOUGHT"},
		text("I look at it. "+testToken+" env-secret-value ghp_0123456789\nabcdefghij "+logstest.Key))
	add("assistant",
		use("t1", "Bash", map[string]any{"command": "go test ./..."}),
		use("t2", "Read", map[string]any{"file_path": "/w/read.go", "limit": 3}),
		use("t3", "Write", map[string]any{"file_path": "/w/new.go", "content": "FILE-CONTENT"}),
		use("t4", "Edit", map[string]any{"file_path": "/w/edit.go", "old_string": "FILE-OLD", "new_string": "FILE-NEW"}),
		use("t5", "Bash", map[string]any{"command": "cat .env"}),
		use("t6", "Bash", map[string]any{"command": "cat > x <<'EOF'\nFILE-HEREDOC\nEOF\necho done"}),
		use("t7", "Agent", map[string]any{"description": "look", "prompt": "THE-SUBPROMPT"}))
	add("user",
		result("t1", true, strings.Repeat("o", 995)+testToken+" more"),
		result("t2", false, "FILE-READ"),
		result("t3", false, "FILE-WRITTEN"),
		result("t4", true, "String to replace not found: FILE-OLD"),
		result("t5", false, []map[string]any{{"type": "text", "text": "FILE-CAT"}}),
		result("t9", false, "FILE-UNKNOWN"))
	add("assistant", text(strings.Repeat("l", 4100)))
	lines = append(lines, `{"type":"assistant","message":{"content":[{"type":"text","text":"BROKEN-LINE"`,
		`not JSON BROKEN-LINE`, `{"type":"assistant","message":{"content":"BROKEN-LINE"}}`,
		`{"type":"result","is_error":false,"num_turns":2,"result":"Finished with env-secret-value."}`)
	path := filepath.Join(t.TempDir(), "stream.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// runCourse runs one session against a viewer and returns what it was sent.
func runCourse(t *testing.T, url, fingerprint string, change func(*Config)) (*fixture, func()) {
	t.Helper()
	f := newFixture(t)
	t.Setenv("COURSE", courseLines(t))
	t.Setenv("SOME_API_KEY", "env-secret-value")
	shipper, err := logs.New(logs.Options{
		URL: url, Key: logstest.Key, Fingerprint: fingerprint, Service: "worker",
		Terminal: slog.NewTextHandler(f, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(shipper.Close)
	f.worker.log = shipper.Logger()
	if change != nil {
		change(&f.worker.config)
	}
	f.run(job("course"))
	return f, shipper.Close
}

var courseMessages = []string{"session text", "session tool call", "session tool result", "session end"}

func TestCourseOfASessionReachesTheViewerFiltered(t *testing.T) {
	viewer := logstest.New(t)
	f, flush := runCourse(t, viewer.URL(), viewer.Fingerprint(), nil)
	flush()

	about := map[string]string{"repo": "owner/repo", "item": "owner/repo#42", "job": "job-17", "lease": "lease-31", "role": "writer"}
	for _, message := range courseMessages {
		viewer.Want(message, about)
	}
	raw := viewer.Raw()
	for _, secret := range []string{
		testToken, "env-secret-value", "ghp_", "abcdefghij", logstest.Key, "THE-PROMPT", "THE-THOUGHT", "THE-SUBPROMPT",
		"FILE-", "BROKEN-LINE",
	} {
		if strings.Contains(raw, secret) {
			t.Errorf("%q was sent", secret)
		}
	}
	viewer.Want("session tool call", map[string]string{"tool": "Bash", "input": `{"command":"go test ./..."}`})
	viewer.Want("session tool call", map[string]string{"tool": "Read", "input": `{"file_path":"/w/read.go"}`})
	viewer.Want("session tool call", map[string]string{"tool": "Write", "input": `{"file_path":"/w/new.go"}`})
	viewer.Want("session tool call", map[string]string{"tool": "Edit", "input": `{"file_path":"/w/edit.go"}`})
	viewer.Want("session tool call", map[string]string{"tool": "Bash", "input": `{"command":"cat \u003e x \u003c\u003c'EOF'\n[not sent]\nEOF\necho done"}`})
	viewer.Want("session tool call", map[string]string{"tool": "Agent", "input": `{"description":"look","prompt":"[not sent]"}`})
	viewer.Want("session end", map[string]string{"outcome": "succeeded", "summary": "Done.", "text": "Finished with [redacted]."})
	viewer.Want("session text", map[string]string{"text": strings.Repeat("l", 4000) + " [cut]"})

	results := map[any]map[string]any{}
	for _, line := range viewer.Lines("session tool result") {
		results[line["call"]] = line
	}
	if len(results) != 6 {
		t.Fatalf("%d results, want 6", len(results))
	}
	if out, _ := results["t1"]["output"].(string); results["t1"]["failed"] != true ||
		out != strings.Repeat("o", 995)+"[reda [cut]" {
		t.Errorf("t1 = %v", results["t1"])
	}
	for _, call := range []string{"t2", "t3", "t4", "t5", "t9"} {
		if results[call]["output"] != notSent {
			t.Errorf("%s = %v", call, results[call])
		}
	}
	// The terminal and the dispatcher get nothing of the course.
	f.logsMu.Lock()
	terminal := f.logs.String()
	f.logsMu.Unlock()
	f.dispatcher.snapshot(func() {
		for _, text := range append([]string{terminal}, f.dispatcher.bodies...) {
			if strings.Contains(text, "I look at it") || strings.Contains(text, "go test ./...") {
				t.Errorf("the course left for another place: %s", text)
			}
		}
	})
}

func TestCourseIsSwitchedOff(t *testing.T) {
	for name, change := range map[string]func(*Config){
		"off":             func(c *Config) { c.SessionLogs = "off" },
		"repository left": func(c *Config) { c.SessionLogsExcept = []string{"a/b", "Owner/Repo"} },
	} {
		t.Run(name, func(t *testing.T) {
			viewer := logstest.New(t)
			_, flush := runCourse(t, viewer.URL(), viewer.Fingerprint(), change)
			flush()
			for _, message := range courseMessages {
				if n := len(viewer.Lines(message)); n != 0 {
					t.Errorf("%d lines %q", n, message)
				}
			}
			if len(viewer.Lines("result sent")) != 1 {
				t.Error("the log of the worker did not reach the viewer")
			}
		})
	}
}

func TestCourseDoesNotChangeTheSession(t *testing.T) {
	type seen struct {
		outcome, result, summary string
		usage                    any
		heartbeatsLost           int
	}
	outcome := func(t *testing.T, down bool, change func(*Config)) seen {
		viewer := logstest.New(t)
		url := viewer.URL()
		if down {
			url = "https://127.0.0.1:1"
		}
		f, _ := runCourse(t, url, viewer.Fingerprint(), change)
		r := f.result()
		if r.Usage == nil || r.Usage.DurationMS == nil {
			t.Fatal("no usage")
		}
		// How long it and its commands ran differs from run to run.
		r.Usage.DurationMS, r.Usage.CommandMS = nil, nil
		return seen{string(r.Outcome), string(r.Result), r.Summary, *r.Usage, f.dispatcher.afterLoss}
	}
	var on, off, down seen
	t.Run("on", func(t *testing.T) { on = outcome(t, false, nil) })
	t.Run("off", func(t *testing.T) { off = outcome(t, false, func(c *Config) { c.SessionLogs = "off" }) })
	t.Run("down", func(t *testing.T) { down = outcome(t, true, nil) })
	if on.outcome != "succeeded" || !reflect.DeepEqual(on, off) || !reflect.DeepEqual(on, down) {
		t.Errorf("on = %+v\noff = %+v\ndown = %+v", on, off, down)
	}
}

// The output of a command in the background comes with the result of another
// tool, which must not send what the command itself would not.
func TestCourseLeavesOutTheOutputOfBackgroundCommands(t *testing.T) {
	for _, tool := range []string{"TaskOutput", "BashOutput", "AgentOutputTool"} {
		t.Run(tool, func(t *testing.T) {
			var sent bytes.Buffer
			c := &course{log: slog.New(slog.NewJSONHandler(&sent, nil)), filter: logs.NewFilter(), calls: map[string]toolCall{}}
			for _, line := range []string{
				`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"b1","name":"Bash","input":{"command":"cat .env","run_in_background":true}}]}}`,
				`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b1","content":"Command running in background with ID: x1"}]}}`,
				`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"b2","name":"` + tool + `","input":{"task_id":"x1"}}]}}`,
				`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b2","content":"DB_PASS=FILE-CONTENT"}]}}`,
			} {
				c.read([]byte(line))
			}
			if out := sent.String(); strings.Contains(out, "FILE-CONTENT") || strings.Count(out, notSent) != 2 || !strings.Contains(out, `"task_id`) {
				t.Errorf("sent:\n%s", out)
			}
		})
	}
}

func TestPrintsFiles(t *testing.T) {
	for command, want := range map[string]bool{
		"cat .env": true, "head -n 20 a.go": true, "cd x && sed -n '1,9p' a.go": true, "/bin/cat a": true,
		`grep -E "a|b" file`: true, "grep -rn foo": true, "rg foo": true, "git diff": true, "git -C x show HEAD:a": true,
		"git log -p": true, "find . | xargs cat": true, "wc -l < a; cat < b": true, "FOO=1 cat a": true,
		"go test ./...": false, "go test ./... 2>&1 | tail -20": false, "go vet ./... | grep error": false,
		"git status": false, "git log --oneline -3": false, "ls -la": false, "cat > x <<EOF\ncat y\nEOF": false,
		"make | head -n 5 > out.txt":    false,
		"find . -print0 | xargs -0 cat": true, "ls | xargs -n1 cat": true, `find . -name .env -exec cat {} \;`: true,
		`echo "$(cat .env)"`: true, "echo \"`cat .env`\"": true, `echo "$(<.env)"`: true, `x="$(cat "$(pwd)/a")"`: true,
		"timeout 5 cat .env": true, "bash -c 'cat .env'": true, `sh -lc "cd x; git show HEAD:a"`: true, "sudo -u a cat .env": true,
		"timeout 600 go test ./...": false, "bash scripts/verify.sh": false, `echo "$(date)"`: false,
		`find . -name '*.go'`: false, "find . -name '*.o' -exec rm {} +": false,
		// A number is an operand unless it is the value of a flag.
		"sed -n '5p' .env": true, "sed 1d .env": true, "grep 404 app.log": true, "grep -n 5432 .env": true,
		"grep -A 3 foo": false, "make | grep -m 1 404": false, "make | tail -fn 20": false, "make | head -c 1k": false,
		// A backslash at the end of a line continues it.
		"cd /repo && \\\n  cat .env": true, "ca\\\nt .env": true, "echo \"$(\\\n cat .env)\"": true,
		// Comments.
		"# don't guess\ncat .env": true, "ls # don't\ncat .env": true, "# see <<EOF\ncat .env": true,
		"ls # cat .env": false, "echo a#b; echo $#": false,
		// Words of the shell before a printer, and redirections.
		"{ cat .env; }": true, "! grep foo .env": true, "if grep -q x .env; then ls; fi": true,
		"while cat .env; do ls; done": true, "until ! head .env; do ls; done": true,
		"cat 2>/dev/null .env": true, "cat 2> /dev/null .env": true, "cat &>/dev/null .env": true,
		"cat >out .env": true, "2>/dev/null cat .env": true, "cat>out .env": true, "< .env cat": true,
		`grep '>' .env`: true, "bash <<< 'cat .env'": true, "make 2>&1 | tail -5": false, "make &>log": false,
		// Only an rg behind a pipe reads no files.
		"rg TOKEN | head": true, "cd x && rg -n TOKEN | head -50": true, "rg TOKEN; ls | wc -l": true,
		"ls || rg TOKEN": true, "ls | wc -l; rg TOKEN": true, "ls | wc -l\nrg TOKEN": true, "rg -e TOKEN | head": true,
		"go test ./... | rg foo": false, "go test ./... |& rg foo": false, "go test ./... |\n  rg foo": false,
		"go test ./... | rg -e foo": false, "go test ./... | rg foo a.go": true, "rg --files | head": false,
		// A pattern or script given by a flag: every operand is a file.
		"grep --regexp=x .env": true, "grep --regexp x .env": true, "grep -efoo .env": true, "grep -ne foo .env": true,
		"grep -f patterns .env": true, "egrep -efoo .env": true, "sed --expression=p .env": true, "sed -nep .env": true,
		"sed -f a.sed .env": true, "awk -f a.awk .env": true, "jq -f a.jq b.json": true, "grep -- -x .env": true,
		"make | grep -e a -e b": false, "make | grep --regexp=x": false, "make | sed -n -e 5p": false,
		"make | sed --expression p": false, "make | grep -eerror": false, "make | grep -- -x": false,
		"grep -rA3 foo": true, "exec cat .env": true,
		// Patches of git.
		"git log -u": true, "git log -L1,5:a.go": true, "git log -L 1,5:a.go": true, "git log -U5": true,
		"bash -c 'git log -u'": true, "git push -u origin x": false, "git add -u": false,
		// The diff of a pull request.
		"gh pr diff 249": true, "gh -R a/b pr diff 249": true, "bash -c 'gh pr diff 1'": true, "gh pr view 249": false,
		// A file that a group of commands reads.
		`while read -r l; do echo "$l"; done < notes.txt`: true, "while read l; do\n echo $l\ndone <notes.txt | head": true,
		"{ read l; echo $l; } < notes.txt": true, "(read l; echo $l) < notes.txt": true, "if read l; then echo $l; fi < notes.txt": true,
		"case a in a) read l; echo $l;; esac < notes.txt": true, "while read -u 3 l; do echo $l; done 3< notes.txt": true,
		"exec < notes.txt; read l; echo $l": true, "read l < notes.txt; echo $l": true, "mapfile -t a < notes.txt; echo ${a[@]}": true,
		`bash -c 'while read l; do echo "$l"; done < notes.txt'`: true,
		"for i in 1 2; do go test ./...; done":                   false, "ls | while read l; do echo $l; done > out.txt": false,
		"bash -c 'for i in 1 2; do go test ./...; done'": false, "(cd x && go test ./...) 2>&1": false,
		// A shift is no here-document, and one without an end may be none.
		"echo $((1<<n))\ncat notes.txt": true, "((x = 1 << n))\ncat notes.txt": true, "echo $(((1<<n)+(1<<m)))\ncat notes.txt": true,
		"echo $((1<<n))\ncat notes.txt\ncat > x <<n\na\nn": true, "echo $((1 +\n1<<n))\ncat notes.txt": true,
		"let 'x=1<<n'\ncat notes.txt": true, "echo $((1<<n))\ngo test ./...": false,
		"echo $((1<<n)); cat > x <<EOF\ncat y\nEOF": false,
		// A here-document that a shell runs.
		"bash <<'EOF'\ncat notes.txt\nEOF": true, "bash -s <<EOF\ncd x\ngit diff\nEOF": true, "ssh h <<'EOF'\ncat notes.txt\nEOF": true,
		"cat <<EOF | bash\ncat notes.txt\nEOF": true, "(cat <<EOF\ncat notes.txt\nEOF\n) | sh": true,
		"sudo bash <<-EOF\n\tbash <<A\n\tcat notes.txt\n\tA\n\tEOF": true, "bash <<'EOF'\ngo test ./...\nEOF": false,
		// An unquoted delimiter expands substitutions.
		"cat <<EOF\n$(cat notes.txt)\nEOF": true, "cat <<EOF\n`cat notes.txt`\nEOF": true, "cat <<EOF\n$(<notes.txt)\nEOF": true,
		"cat > x <<EOF\n$(ca\\\nt notes.txt)\nEOF": true, "cat <<'EOF'\n$(cat notes.txt)\nEOF": false,
		"cat <<EOF\n$(date)\nEOF": false, "cat <<A <<'B'\n$(date)\nA\n$(cat notes.txt)\nB": false,
	} {
		if got := printsFiles(command); got != want {
			t.Errorf("printsFiles(%q) = %v", command, got)
		}
	}
}

// printsFiles runs in the reader of the harness output, so its time must not
// grow with the square of a command.
func TestPrintsFilesBoundsItsWork(t *testing.T) {
	for _, command := range []string{
		"echo " + strings.Repeat("`", 20000),
		"echo " + strings.Repeat("$(", 20000),
		"echo " + strings.Repeat("$(date) ", 5000),
		strings.Repeat("echo `date`\n", 5000),
		strings.Repeat("bash <<a\n", 5000) + strings.Repeat("a\n", 5000),
	} {
		start := time.Now()
		got := printsFiles(command)
		if took := time.Since(start); !got || took > 5*time.Second {
			t.Errorf("printsFiles(%.20q...) = %v after %s", command, got, took)
		}
	}
}

func TestTextOfHereDocumentsIsLeftOut(t *testing.T) {
	for command, want := range map[string]string{
		// Only the exact line ends <<, and tabs alone may stand before that of <<-.
		"cat > s.sh <<'EOF'\nif x; then\n  cat <<-EOF\n  a\n  EOF\nLEAK=1\nfi\nEOF": "cat > s.sh <<'EOF'\n[not sent]\nEOF",
		"cat <<EOF\n\tEOF\nEOF \nFILE\nEOF\nls":                                     "cat <<EOF\n[not sent]\nEOF\nls",
		"cat <<-EOF\n  EOF\nFILE\n\t\tEOF\nls":                                      "cat <<-EOF\n[not sent]\n\t\tEOF\nls",
		// A backslash continues a line unless the delimiter is quoted.
		"cat <<EOF\nFILE \\\nEOF\nFILE\nEOF\nls": "cat <<EOF\n[not sent]\nEOF\nls",
		"cat <<EOF\nFILE \\\\\nEOF\nls":          "cat <<EOF\n[not sent]\nEOF\nls",
		"cat <<'EOF'\nFILE \\\nEOF\nls":          "cat <<'EOF'\n[not sent]\nEOF\nls",
		// The delimiter is any word, without its quotes.
		"cat <<'1'\nFILE\n1\nls":                       "cat <<'1'\n[not sent]\n1\nls",
		"cat <<$'EOF'\nFILE\nEOF\nls":                  "cat <<$'EOF'\n[not sent]\nEOF\nls",
		"cat << \"END OF\" > a\nEND\nFILE\nEND OF\nls": "cat << \"END OF\" > a\n[not sent]\nEND OF\nls",
		"cat <<E\"O\"F-1\nEOF\nFILE\nEOF-1\nls":        "cat <<E\"O\"F-1\n[not sent]\nEOF-1\nls",
		"cat <<\\.\nFILE\n.\nls":                       "cat <<\\.\n[not sent]\n.\nls",
		"cat <<''\nFILE\n\nls":                         "cat <<''\n[not sent]\n\nls",
		"bash -c \"cat <<EOF\nFILE\nEOF\n\"":           "bash -c \"cat <<EOF\n[not sent]\nEOF\n\"",
		"cat <<A <<B\nFILE\nA\nFILE\nB\nls":            "cat <<A <<B\n[not sent]\nA\n[not sent]\nB\nls",
		"cat <<< 'x'\nls":                              "cat <<< 'x'\nls",
	} {
		if got := heredocsLeftOut(command); got != want {
			t.Errorf("heredocsLeftOut(%q) = %q, want %q", command, got, want)
		}
	}
}

func TestWrittenContentsAreLeftOut(t *testing.T) {
	for command, want := range map[string]string{
		"echo 'FILE-CONTENT' > a.txt":                      "echo [not sent] > a.txt",
		"echo FILE-A \"FILE\n-B\" >> a.txt && ls":          "echo [not sent] >> a.txt && ls",
		"> a.txt echo FILE-A":                              "> a.txt echo [not sent]",
		"echo FILE-A > a.txt FILE-B":                       "echo [not sent] > a.txt [not sent]",
		"cd x; sudo printf '%s' FILE\\ A &> a":             "cd x; sudo printf [not sent] &> a",
		"printf 'FILE-CONTENT' | tee a.txt":                "printf [not sent] | tee a.txt",
		"echo FILE-A | base64 -d | sudo tee -a a":          "echo [not sent] | base64 -d | sudo tee -a a",
		"echo FILE-A | base64 -d > a":                      "echo [not sent] | base64 -d > a",
		"echo FILE-A > >(cat)":                             "echo [not sent] > >(cat)",
		"{ echo FILE-A; echo FILE-B; } > a":                "{ echo [not sent]; echo [not sent]; } > a",
		"(echo FILE-A; echo FILE-B) | tee a":               "(echo [not sent]; echo [not sent]) | tee a",
		"for i in 1; do echo FILE-A; done > a":             "for i in 1; do echo [not sent]; done > a",
		"echo $(date) FILE-A > a":                          "echo [not sent](date) [not sent] > a",
		"cat > a <<< 'FILE-A'":                             "cat > a <<< [not sent]",
		"bash -c 'echo FILE-A > a'":                        "bash -c [not sent]",
		"echo 'FILE-A":                                     "echo [not sent]",
		"echo done; go build > log":                        "echo done; go build > log",
		"echo done | cat; ls | tee a":                      "echo done | cat; ls | tee a",
		"echo wrong >&2; echo a 2>/dev/null; echo b 2>&1":  "echo wrong >&2; echo a 2>/dev/null; echo b 2>&1",
		"echo 'a > b' | wc -c; git commit -m 'echo c > d'": "echo 'a > b' | wc -c; git commit -m 'echo c > d'",
	} {
		if got := writtenLeftOut(command); got != want {
			t.Errorf("writtenLeftOut(%q) = %q, want %q", command, got, want)
		}
	}
	c := &course{filter: logs.NewFilter()}
	input := c.input("Bash", map[string]any{"command": "cat > x <<EOF\ndon't\nEOF\necho 'FILE-A' > a", "description": "Write a"})
	if strings.Contains(input, "FILE-A") || strings.Contains(input, "don't") || !strings.Contains(input, "Write a") {
		t.Errorf("input = %s", input)
	}
}

func TestSessionLogsOfTheConfiguration(t *testing.T) {
	good := "slots: 1\nrepositories: /r/{owner}/{repo}\nharnesses: [{harness: claude, accounts: [a]}]\n" +
		"dispatcher_fingerprint: sha256:" + strings.Repeat("a", 64) + "\n"
	for extra, ok := range map[string]bool{
		"": true, "session_logs: off\n": true, "session_logs: on\n": true,
		"session_logs_except: [a/b]\n": true, "session_logs: never\n": false, "session_logs_except: [b]\n": false,
	} {
		path := filepath.Join(t.TempDir(), "worker.yaml")
		if err := os.WriteFile(path, []byte(good+extra), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(path); (err == nil) != ok {
			t.Errorf("%q: %v", extra, err)
		}
	}
}
