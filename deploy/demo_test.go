package deploy

import (
	"bytes"
	"fmt"
	"image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/browsertest"
)

// The demo is a project of its own on loopback, without a way out and without a
// restart policy: nothing of it can touch an instance on the same machine.
func TestDemoComposeIsIsolated(t *testing.T) {
	compose := readFile(t, "compose.demo.yaml")
	if !strings.Contains(compose, "\nname: partition-demo\n") {
		t.Error("no project name of its own")
	}
	for _, other := range []string{"compose.yaml", "compose.keycloak.yaml", "compose.dispatcher.yaml"} {
		if strings.Contains(readFile(t, other), "name: partition-demo") {
			t.Errorf("%s has the name of the demo", other)
		}
	}
	for _, shared := range []string{"external:", "container_name:", "deploy_default", "partition-data", "extends:", "env_file:", "0.0.0.0"} {
		if strings.Contains(compose, shared) {
			t.Errorf("the demo names %q", shared)
		}
	}
	_, services, _ := strings.Cut(compose, "\nservices:\n")
	services, _, _ = strings.Cut(services, "\nvolumes:\n")
	count := len(regexp.MustCompile(`(?m)^  [a-z][a-z-]*:$`).FindAllString(services, -1))
	if restarts := strings.Count(compose, `restart: "no"`); restarts != count || strings.Count(compose, "restart:") != count {
		t.Errorf("%d services, %d without restart", count, restarts)
	}
	if ports := regexp.MustCompile(`(?m)^ +ports:\n +- "([^"]+)"`).FindAllStringSubmatch(compose, -1); len(ports) != 1 ||
		strings.Count(compose, "ports:") != 1 || !strings.HasPrefix(ports[0][1], "127.0.0.1:") {
		t.Errorf("published ports: %v", ports)
	}
	if !strings.Contains(compose, "  inside:\n    internal: true") || strings.Count(compose, "networks: [inside, outside]") != 1 {
		t.Error("only the proxy may have a way out")
	}
	// No password and no certificate is in a file of the demo.
	for _, name := range []string{"compose.demo.yaml", "demo/partition.yaml", "demo/nginx.conf", "demo/prepare.sh", "demo/account.sh"} {
		if text := readFile(t, name); strings.Contains(text, "BEGIN ") || regexp.MustCompile(`(?m)PASSWORD: [^\s$]`).MatchString(text) {
			t.Errorf("%s holds a secret", name)
		}
	}
	// The port workers take jobs at is nowhere to be reached.
	if strings.Contains(readFile(t, "demo/nginx.conf"), "dispatcher:8443") {
		t.Error("the proxy passes to the worker listener")
	}
	config := readFile(t, "demo/partition.yaml")
	if regexp.MustCompile(`(?m)^github:`).MatchString(config) {
		t.Error("the demo has a github section")
	}
	script := readFile(t, "../scripts/demo.sh")
	for _, want := range []string{"--project-name", "--env-file /dev/null"} {
		if !strings.Contains(script, want) {
			t.Errorf("demo.sh lacks %q", want)
		}
	}
}

// signInDemo signs the user of the demo in, from its start page to the app.
func signInDemo(b *browsertest.Browser, address, user, password string) {
	b.Call("Page.navigate", map[string]any{"url": address + "/"})
	button := `[...document.querySelectorAll('button')].find((n) => n.textContent.trim() === 'Sign in')`
	b.Until("the sign-in page", button+` !== undefined`, time.Minute)
	b.Eval(button + `.click()`)
	b.Until("the form of Keycloak", `document.querySelector('#username') !== null && location.origin === '`+address+`'`, time.Minute)
	b.Eval(`document.querySelector('#username').value = '` + user + `'; document.querySelector('#password').value = '` + password + `';
		document.querySelector('#kc-login').click()`)
}

// The demo starts with its one command in a project of its own, a person signs
// in and sees the data, and down --volumes leaves nothing behind.
func TestDemoStartsAndSignsIn(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	if exec.Command("docker", "info").Run() != nil || exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("Docker with Compose is not available")
	}
	chrome := browsertest.Chrome(t)
	// verify.sh builds the web app first; without it there is nothing to see.
	if _, err := os.Stat("../internal/web/static/app/index.html"); err != nil {
		t.Skip("the web app is not built: npm run build in web/")
	}
	var env []string
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "PARTITION_DEMO_") && !strings.HasPrefix(v, "COMPOSE_") {
			env = append(env, v)
		}
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	listener.Close()
	id := fmt.Sprintf("partition-demo-test-%d-%d", os.Getpid(), time.Now().UnixNano())
	image := id + ":demo"
	env = append(env, "PARTITION_DEMO_PROJECT="+id, "PARTITION_DEMO_PORT="+port,
		// A name of the caller's Compose must not lead elsewhere.
		"COMPOSE_PROJECT_NAME=partition-somewhere-else")
	run := runner(t, env)

	// The image is built as the script builds it, under a name of this test.
	arch := strings.TrimSpace(run("docker", "version", "--format", "{{.Server.Arch}}"))
	archives := t.TempDir()
	runner(t, append(slices.Clone(env), "PARTITION_RELEASE_PLATFORMS=linux/"+arch))(
		"bash", "../scripts/release-archives.sh", "demo", archives)
	t.Cleanup(func() { _ = exec.Command("docker", "image", "rm", "--force", image).Run() })
	run("bash", "../scripts/build-image.sh", "demo", archives, image)
	env = append(env, "PARTITION_DEMO_IMAGE="+image)
	run = runner(t, env)

	demo := func(args ...string) string {
		t.Helper()
		return run("bash", append([]string{"../scripts/demo.sh"}, args...)...)
	}
	removed := false
	t.Cleanup(func() {
		if t.Failed() {
			cmd := exec.Command("bash", "../scripts/demo.sh", "logs", "--tail", "40")
			cmd.Env = env
			out, _ := cmd.CombinedOutput()
			t.Logf("demo:\n%s", out)
		}
		if !removed {
			cmd := exec.Command("bash", "../scripts/demo.sh", "down", "--volumes", "--timeout", "5")
			cmd.Env = env
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("could not remove the project %s: %v\n%s", id, err, out)
			}
		}
	})

	out := demo()
	login := regexp.MustCompile(`Address:\s+(https://localhost:\d+)\s+User:\s+(\S+)\s+Password:\s+([0-9a-f]{48})\n`).FindStringSubmatch(out)
	if login == nil {
		t.Fatalf("no address and login:\n%s", out)
	}
	address, user, password := login[1], login[2], login[3]
	if address != "https://localhost:"+port {
		t.Errorf("address = %s", address)
	}
	// A second start loads nothing again and keeps the login.
	if again := demo(); !strings.Contains(again, password) {
		t.Errorf("the second start has another login:\n%s", again)
	}

	published := 0
	for _, c := range strings.Fields(run("docker", "ps", "--all", "--quiet", "--filter", "label=com.docker.compose.project="+id)) {
		ports := run("docker", "inspect", "--format", "{{range $p, $b := .HostConfig.PortBindings}}{{range $b}}{{.HostIp}} {{end}}{{end}}", c)
		for _, ip := range strings.Fields(ports) {
			published++
			if ip != "127.0.0.1" {
				t.Errorf("a port is bound to %s", ip)
			}
		}
		if policy := strings.TrimSpace(run("docker", "inspect", "--format", "{{.HostConfig.RestartPolicy.Name}}", c)); policy != "no" {
			t.Errorf("restart policy %q", policy)
		}
	}
	if published != 1 {
		t.Errorf("%d published ports, want that of the proxy alone", published)
	}
	// The dispatcher has no way to GitHub, and nobody can reach the port
	// workers take jobs at.
	dispatcher := strings.TrimSpace(demo("ps", "--quiet", "dispatcher"))
	networks := strings.Fields(run("docker", "inspect", "--format", "{{range $n, $v := .NetworkSettings.Networks}}{{$n}} {{end}}", dispatcher))
	if len(networks) != 1 || strings.TrimSpace(run("docker", "network", "inspect", "--format", "{{.Internal}}", networks[0])) != "true" {
		t.Errorf("networks of the dispatcher: %v", networks)
	}
	if log := demo("logs", "dispatcher"); strings.Contains(log, "Reading GitHub") || strings.Contains(log, "level=ERROR") ||
		strings.Contains(log, "level=WARN") {
		t.Errorf("dispatcher:\n%s", log)
	}

	b := browsertest.Start(t, chrome)
	b.Call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": false})
	signInDemo(b, address, user, password)
	// The control room: what needs a person, runs and waits, workers, figures.
	b.Until("the control room", `document.querySelectorAll('app-rows a:not(.poimen)').length === 13`, time.Minute)
	rows := func(section string, n int) {
		b.Expect(section, fmt.Sprintf(`document.querySelectorAll('section[aria-labelledby="%s"] app-rows a:not(.poimen)').length === %d`, section, n))
	}
	rows("needs", 5)
	rows("running", 3)
	rows("waiting", 5)
	b.Expect("blocked issues", `document.querySelector('#waiting-list').textContent.includes('Blocked by acme/shop#111.')`)
	b.Expect("workers that are not silent", `document.querySelectorAll('app-workers li').length === 2
		&& document.querySelector('app-workers .silent') === null`)
	b.Until("the figures of today", `(() => {
		const figures = Object.fromEntries([...document.querySelectorAll('app-today > dl > dt')]
			.map((n) => [n.textContent.trim(), n.nextElementSibling.textContent.trim()]));
		return figures['Merged'] === '4' && figures['Merged by hand'] === '1' && figures['Handed over'] === '3' && ['Accepted to merged', 'Waited for start', 'Start to merged']
			.every((name) => name in figures && figures[name] !== 'missing');
	})()`, 30*time.Second)
	b.Screenshot("demo-control-room.png")

	open := func(path, what, script string) {
		b.Call("Page.navigate", map[string]any{"url": address + path})
		b.Until(what, script, time.Minute)
		b.Screenshot("demo-" + strings.ReplaceAll(strings.Trim(path, "/"), "/", "-") + ".png")
	}
	open("/board", "the board", `document.querySelectorAll('app-board li').length === 8
		&& document.querySelector('app-board').textContent.includes('Merged items: 5')`)
	open("/releases", "the releases", `document.querySelectorAll('app-releases-page [data-repo]').length === 2
		&& document.querySelectorAll('app-releases-page .command').length === 2
		&& document.querySelector('app-releases-page').textContent.includes('Waiting for approval')
		&& document.querySelector('app-releases-page').textContent.includes('Open release: none')`)
	open("/intake", "the intake", `document.querySelectorAll('app-intake-page [data-repo]').length === 2
		&& document.querySelectorAll('app-intake-page [data-issue]').length === 4
		&& document.querySelectorAll('app-intake-page .command').length === 2`)
	open("/workers", "the workers", `document.querySelectorAll('app-workers-page .cards > li').length === 2
		&& document.querySelectorAll('app-workers-page .worktrees li').length === 2
		&& document.querySelectorAll('app-workers-page .worktrees hx-tag').length === 1
		&& document.querySelector('app-workers-page .worktrees').textContent.includes('Safe to remove: merged')
		&& document.querySelectorAll('app-workers-page .cards > li hx-tag').length === 3`)
	open("/tasks", "the tasks", `document.querySelectorAll('app-tasks-page li[data-task]').length === 3`)
	open("/items/acme/shop/103", "an item a person merged",
		`document.querySelector('app-item').textContent.includes('A person merged it after the handover.')`)
	open("/items/acme/mobile/41", "the page of an item", `document.querySelectorAll('app-item [data-entry]').length > 3`)

	screenshots(t, env, image, id)

	demo("down", "--volumes", "--timeout", "10")
	removed = true
	filter := "label=com.docker.compose.project=" + id
	for _, list := range [][]string{{"ps", "--all"}, {"volume", "ls"}, {"network", "ls"}} {
		if left := run("docker", append(slices.Clone(list), "--quiet", "--filter", filter)...); left != "" {
			t.Errorf("docker %s left %s", strings.Join(list, " "), left)
		}
	}
}

// screenshots.sh takes its pictures from a demo of its own, removes that one
// again, also when it fails, and does not touch the demo that runs.
func screenshots(t *testing.T, env []string, image, running string) {
	t.Helper()
	ids := func(project string) string {
		t.Helper()
		filter := "label=com.docker.compose.project=" + project
		out := runner(t, env)("docker", "ps", "--all", "--no-trunc", "--filter", filter, "--format", "{{.ID}} {{.State}}")
		lines := strings.Split(strings.TrimSpace(out), "\n")
		slices.Sort(lines)
		return strings.Join(lines, "\n")
	}
	left := func(project string) {
		t.Helper()
		filter := "label=com.docker.compose.project=" + project
		for _, list := range [][]string{{"ps", "--all"}, {"volume", "ls"}, {"network", "ls"}} {
			if out := runner(t, env)("docker", append(slices.Clone(list), "--quiet", "--filter", filter)...); out != "" {
				t.Errorf("screenshots.sh left %s of %s: %s", strings.Join(list, " "), project, out)
			}
		}
	}
	before := ids(running)
	script := func(project, dir, chrome string, pages ...string) (string, error) {
		cmd := exec.Command("bash", append([]string{"../scripts/screenshots.sh"}, pages...)...)
		cmd.Env = append(slices.Clone(env), "PARTITION_DEMO_IMAGE="+image,
			"PARTITION_SCREENSHOTS_PROJECT="+project, "PARTITION_SCREENSHOTS_DIR="+dir)
		if chrome != "" {
			cmd.Env = append(cmd.Env, "PARTITION_CHROME="+chrome)
		}
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	dir := t.TempDir()
	if out, err := script(running+"-pictures", dir, ""); err != nil {
		t.Fatalf("screenshots.sh: %v\n%s", err, out)
	}
	left(running + "-pictures")
	var want []string
	for _, page := range []string{"control-room", "control-room-narrow", "board", "board-narrow", "items", "items-narrow", "releases", "releases-narrow", "intake", "intake-narrow", "flows", "flows-narrow", "workers", "workers-narrow", "tasks", "tasks-narrow", "dashboard", "dashboard-narrow", "settings", "settings-workers", "settings-workers-narrow", "settings-worker", "settings-worker-narrow", "item-handed-over", "item-handed-over-narrow", "item-flow", "item-merged-by-person"} {
		for _, theme := range []string{"dark", "light"} {
			want = append(want, page+"-"+theme+".png")
		}
	}
	for _, name := range want {
		// The pictures of the repository are those the script takes.
		for _, d := range []string{dir, "../docs/images"} {
			data, err := os.ReadFile(filepath.Join(d, name))
			if err != nil {
				t.Error(err)
				continue
			}
			config, err := png.DecodeConfig(bytes.NewReader(data))
			width := pictureWidth
			if strings.Contains(name, "narrow") {
				width = narrowWidth
			}
			if err != nil || config.Width != width*pictureScale || len(data) >= maxPicture {
				t.Errorf("%s/%s: %d pixels wide, %d bytes, %v", d, name, config.Width, len(data), err)
			}
		}
	}

	// A browser that does not answer: the demo has started by then.
	broken, err := exec.LookPath("false")
	if err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	if out, err := script(running+"-broken", empty, broken); err == nil || !strings.Contains(out, "TestTakeScreenshots") {
		t.Errorf("with a broken browser: %v\n%s", err, out)
	}
	left(running + "-broken")
	if entries, err := os.ReadDir(empty); err != nil || len(entries) != 0 {
		t.Errorf("pictures of a failed run: %v, %v", entries, err)
	}

	// With pages named it writes their pictures and no other file, and none when
	// it fails.
	named := t.TempDir()
	others := []string{"control-room-light.png", "notes.txt"}
	for _, name := range others {
		if err := os.WriteFile(filepath.Join(named, name), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what string, pictures []string) {
		t.Helper()
		entries, err := os.ReadDir(named)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range entries {
			got = append(got, e.Name())
		}
		want := slices.Sorted(slices.Values(append(slices.Clone(others), pictures...)))
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
		for _, name := range others {
			if text := readFile(t, filepath.Join(named, name)); text != "old" {
				t.Errorf("%s: %s is changed", what, name)
			}
		}
	}
	if out, err := script(running+"-failed", named, broken, "board"); err == nil {
		t.Errorf("a named page with a broken browser:\n%s", out)
	}
	check("a failed run", nil)
	if out, err := script(running+"-named", named, "", "settings", "board"); err != nil {
		t.Fatalf("screenshots.sh settings board: %v\n%s", err, out)
	}
	left(running + "-named")
	check("settings and board", files(t, "settings", "board"))

	// A project that exists is not taken over, and so not removed.
	if out, err := script(running, empty, ""); err == nil || !strings.Contains(out, "exists already") {
		t.Errorf("the running project: %v\n%s", err, out)
	}
	if after := ids(running); after != before {
		t.Errorf("the running demo changed:\n%s\nthen:\n%s", before, after)
	}
}
