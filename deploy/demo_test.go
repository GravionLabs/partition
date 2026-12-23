package deploy

import (
	"fmt"
	"net"
	"os"
	"os/exec"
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
	b.Call("Page.navigate", map[string]any{"url": address + "/"})
	button := `[...document.querySelectorAll('button')].find((n) => n.textContent.trim() === 'Sign in')`
	b.Until("the sign-in page", button+` !== undefined`, time.Minute)
	b.Eval(button + `.click()`)
	b.Until("the form of Keycloak", `document.querySelector('#username') !== null && location.origin === '`+address+`'`, time.Minute)
	b.Eval(`document.querySelector('#username').value = '` + user + `'; document.querySelector('#password').value = '` + password + `';
		document.querySelector('#kc-login').click()`)

	// The control room: what needs a person, runs and waits, workers, figures.
	b.Until("the control room", `document.querySelectorAll('app-rows a:not(.poimen)').length === 10`, time.Minute)
	rows := func(section string, n int) {
		b.Expect(section, fmt.Sprintf(`document.querySelectorAll('section[aria-labelledby="%s"] app-rows a:not(.poimen)').length === %d`, section, n))
	}
	rows("needs", 2)
	rows("running", 3)
	rows("waiting", 5)
	b.Expect("blocked issues", `document.querySelector('#waiting-list').textContent.includes('Blocked by acme/shop#111.')`)
	b.Expect("workers that are not silent", `document.querySelectorAll('app-workers li').length === 2
		&& document.querySelector('app-workers .silent') === null`)
	b.Until("the figures of today", `(() => {
		const figures = Object.fromEntries([...document.querySelectorAll('app-today dt')]
			.map((n) => [n.textContent.trim(), n.nextElementSibling.textContent.trim()]));
		return figures['Merged'] === '4' && figures['Handed over'] === '2' && figures['Median to merge'] !== 'missing';
	})()`, 30*time.Second)
	b.Screenshot("demo-control-room.png")

	open := func(path, what, script string) {
		b.Call("Page.navigate", map[string]any{"url": address + path})
		b.Until(what, script, time.Minute)
		b.Screenshot("demo-" + strings.ReplaceAll(strings.Trim(path, "/"), "/", "-") + ".png")
	}
	open("/board", "the board", `document.querySelectorAll('app-board a').length === 8
		&& document.querySelector('app-board').textContent.includes('Merged items: 4')`)
	open("/workers", "the workers", `document.querySelectorAll('app-workers-page li').length === 2`)
	open("/items/acme/mobile/41", "the page of an item", `document.querySelectorAll('app-item [data-entry]').length > 3`)

	demo("down", "--volumes", "--timeout", "10")
	removed = true
	filter := "label=com.docker.compose.project=" + id
	for _, list := range [][]string{{"ps", "--all"}, {"volume", "ls"}, {"network", "ls"}} {
		if left := run("docker", append(slices.Clone(list), "--quiet", "--filter", filter)...); left != "" {
			t.Errorf("docker %s left %s", strings.Join(list, " "), left)
		}
	}
}
