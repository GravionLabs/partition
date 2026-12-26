package deploy

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var dispatcherFiles = []string{"compose.dispatcher.yaml", "compose.dispatcher.web.yaml"}

func TestDispatcherComposeRunsByHandOnLoopback(t *testing.T) {
	for _, name := range dispatcherFiles {
		compose := readFile(t, name)
		for _, line := range strings.Split(compose, "\n") {
			if strings.Contains(line, "restart:") && !strings.Contains(line, `restart: "no"`) {
				t.Errorf("%s: restart policy: %s", name, strings.TrimSpace(line))
			}
			if strings.HasPrefix(line, `      - "`) && !strings.HasPrefix(line, `      - "${PARTITION_BIND_ADDRESS:-127.0.0.1}:`) {
				t.Errorf("%s: port not bound to loopback by default: %s", name, strings.TrimSpace(line))
			}
		}
		if strings.Contains(compose, "0.0.0.0") {
			t.Errorf("%s names 0.0.0.0", name)
		}
	}
	compose := readFile(t, "compose.dispatcher.yaml")
	if n := strings.Count(compose, `restart: "no"`); n != 2 {
		t.Errorf("%d services without restart, want 2", n)
	}
}

// runner runs one command and fails the test when it fails.
func runner(t *testing.T, env []string) func(name string, args ...string) string {
	return func(name string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("%s %s: %v\n%s%s", name, strings.Join(args, " "), err, stdout.String(), stderr.String())
		}
		return stdout.String()
	}
}

// The image is built from a release archive and runs against a Postgres of its
// own Compose project, which alone is started and removed.
func TestTheImageRunsTheDispatcherWithCompose(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	if exec.Command("docker", "info").Run() != nil || exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("Docker with Compose is not available")
	}
	heavyStack(t, 5*time.Minute)
	var env []string
	// A value of the caller would win over the env file of this test.
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "PARTITION_") && !strings.HasPrefix(v, "POSTGRES_") && !strings.HasPrefix(v, "COMPOSE_") {
			env = append(env, v)
		}
	}
	run := runner(t, env)
	arch := strings.TrimSpace(run("docker", "version", "--format", "{{.Server.Arch}}"))

	const version = "9.8.7-test"
	id := fmt.Sprintf("partition-image-test-%d-%d", os.Getpid(), time.Now().UnixNano())
	image := id + ":" + version
	archives := t.TempDir()
	withoutApp := ""
	// verify.sh builds the web app first; without it the binary has a stand-in.
	_, err := os.Stat("../internal/web/static/app/index.html")
	built := err == nil
	if !built {
		withoutApp = "1"
	}
	runner(t, append(slices.Clone(env), "PARTITION_RELEASE_PLATFORMS=linux/"+arch,
		"PARTITION_RELEASE_WITHOUT_APP="+withoutApp))("bash", "../scripts/release-archives.sh", version, archives)
	t.Cleanup(func() { _ = exec.Command("docker", "image", "rm", "--force", image).Run() })
	run("bash", "../scripts/build-image.sh", version, archives, image)

	if got := run("docker", "run", "--rm", "--network", "none", image, "version"); got != "partition "+version+"\n" {
		t.Errorf("version in the image = %q", got)
	}
	checkImageContent(t, run, image, id)

	config := t.TempDir()
	// The container runs as the owner of the files, never as root.
	uid, gid := os.Getuid(), os.Getgid()
	if uid == 0 || runtime.GOOS == "windows" {
		uid, gid = 65532, 65532
		if err := os.Chmod(config, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	user := strconv.Itoa(uid) + ":" + strconv.Itoa(gid)
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(config, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chown(path, uid, gid); err != nil {
			t.Fatal(err)
		}
	}
	write("partition.yaml", `request_timeout: 30s
web:
  issuer: https://issuer.invalid/realms/partition
  audience: partition-dispatcher
  client_id: partition-web
  keys_url: https://issuer.invalid/realms/partition/protocol/openid-connect/certs
  roles_claim: realm_access.roles
  admin_role: partition-admin
  operator_role: partition-operator
flows:
  standard: {flow: default}
routes:
  - {policy: standard}
`)
	if os.Getuid() == 0 {
		if err := os.Chown(config, uid, gid); err != nil {
			t.Fatal(err)
		}
	}
	// cert init of the image writes the certificates as that user.
	var fingerprint string
	for _, name := range []string{"dispatcher", "web"} {
		out := run("docker", "run", "--rm", "--network", "none", "--user", user,
			"--volume", config+":/etc/partition", image, "cert", "init", "--host", "localhost",
			"--cert", "/etc/partition/"+name+".crt", "--key", "/etc/partition/"+name+".key")
		if name == "dispatcher" {
			fingerprint = strings.TrimSpace(out)
		}
	}

	envFile := filepath.Join(t.TempDir(), "env")
	values := fmt.Sprintf("POSTGRES_PASSWORD=test\nPARTITION_IMAGE=%s\nPARTITION_UID=%d\nPARTITION_GID=%d\n"+
		"PARTITION_CONFIG_DIR=%s\nPARTITION_PORT=\nPARTITION_WEB_PORT=\n", image, uid, gid, config)
	if err := os.WriteFile(envFile, []byte(values), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"compose", "--project-name", id, "--env-file", envFile,
		"--file", dispatcherFiles[0], "--file", dispatcherFiles[1]}
	compose := func(command ...string) string {
		t.Helper()
		return run("docker", append(slices.Clone(args), command...)...)
	}
	t.Cleanup(func() {
		if t.Failed() {
			cmd := exec.Command("docker", append(slices.Clone(args), "logs", "dispatcher")...)
			cmd.Env = env
			out, _ := cmd.CombinedOutput()
			t.Logf("dispatcher:\n%s", out)
		}
		cmd := exec.Command("docker", append(slices.Clone(args), "down", "--volumes", "--timeout", "5")...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("could not remove the project %s: %v\n%s", id, err, out)
		}
	})

	once := func(command ...string) string {
		t.Helper()
		return compose(append([]string{"run", "--rm", "-T", "dispatcher"}, command...)...)
	}
	compose("up", "--detach", "--wait", "postgres")
	once("db", "migrate")
	once("user", "create", "alice")
	once("settings", "repo", "add", "acme/shop", "--base", "release/next", "--user", "alice", "--by", "alice")
	if out := once("config", "check", "/etc/partition/partition.yaml"); !strings.Contains(out, "passes all checks") {
		t.Errorf("config check: %s", out)
	}
	write("read.token", once("token", "create-read", "alice"))

	compose("up", "--detach", "dispatcher")
	address := func(port string) string {
		t.Helper()
		got := strings.TrimSpace(compose("port", "dispatcher", port))
		if !strings.HasPrefix(got, "127.0.0.1:") {
			t.Fatalf("port %s is published on %q, not on loopback", port, got)
		}
		return got
	}
	address("8443")
	web := "https://" + address("8446")
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		// The certificate of this test is self-signed.
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}}
	get := func(path string) (string, error) {
		res, err := client.Get(web + path)
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err == nil && res.StatusCode != http.StatusOK {
			err = errors.New(res.Status)
		}
		return string(body), err
	}
	var page string
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(200 * time.Millisecond) {
		if page, err = get("/"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no sign-in page: %v", err)
		}
	}
	// The app is the sign-in page until a person signed in.
	mark := "<app-root"
	if !built {
		mark = "web app is missing"
		t.Log("the web app is not built; the stand-in is expected")
	}
	if !strings.Contains(page, mark) {
		t.Errorf("sign-in page lacks %q:\n%s", mark, page)
	}
	if settings, err := get("/config.json"); err != nil || !strings.Contains(settings, `"client_id":"partition-web"`) {
		t.Errorf("sign-in settings = %q, %v", settings, err)
	}

	out := compose("exec", "-T", "dispatcher", "/usr/local/bin/partition", "status",
		"--dispatcher", "https://dispatcher:8443", "--token-file", "/etc/partition/read.token", "--fingerprint", fingerprint)
	if out == "" {
		t.Error("status printed nothing")
	}

	container := strings.TrimSpace(compose("ps", "--quiet", "dispatcher"))
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(500 * time.Millisecond) {
		status := strings.TrimSpace(run("docker", "inspect", "--format", "{{.State.Health.Status}}", container))
		if status == "healthy" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the container is %s: %s", status, run("docker", "inspect", "--format", "{{json .State.Health}}", container))
		}
	}
	if got := strings.TrimSpace(run("docker", "inspect", "--format", "{{.Config.User}}", container)); got != user {
		t.Errorf("the container runs as %q, want %q", got, user)
	}
	start := time.Now()
	run("docker", "stop", "--time", "30", container)
	if took := time.Since(start); took >= 30*time.Second {
		t.Errorf("docker stop took %s", took)
	}
	// 137 is the kill after the grace time.
	if code := strings.TrimSpace(run("docker", "inspect", "--format", "{{.State.ExitCode}}", container)); code != "0" {
		t.Errorf("exit code after docker stop = %s", code)
	}
}

// checkImageContent looks at the user and the files of the image.
func checkImageContent(t *testing.T, run func(string, ...string) string, image, name string) {
	t.Helper()
	user := strings.TrimSpace(run("docker", "image", "inspect", "--format", "{{.Config.User}}", image))
	if uid, _, _ := strings.Cut(user, ":"); uid == "" || uid == "0" || uid == "root" {
		t.Errorf("the image runs as %q", user)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "--force", name).Run() })
	run("docker", "create", "--name", name, image)
	export := filepath.Join(t.TempDir(), "image.tar")
	run("docker", "export", "--output", export, name)
	file, err := os.Open(export)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	found := map[string]bool{}
	for reader := tar.NewReader(file); ; {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		path := strings.TrimPrefix(header.Name, "./")
		found[path] = true
		base := filepath.Base(path)
		ofSystem := strings.HasPrefix(path, "etc/ssl/") || strings.HasPrefix(path, "usr/share/")
		if base == "pg_dump" || base == "sh" || base == "partition.yaml" || strings.HasPrefix(path, "etc/partition") ||
			!ofSystem && slices.Contains([]string{".key", ".crt", ".pem", ".token", ".env"}, filepath.Ext(base)) {
			t.Errorf("the image holds %s", path)
		}
	}
	for _, want := range []string{"usr/local/bin/partition", "etc/ssl/certs/ca-certificates.crt", "usr/share/zoneinfo/Europe/Berlin"} {
		if !found[want] {
			t.Errorf("the image lacks %s", want)
		}
	}
}

// The image has no shell: the health check of the compose file is the binary
// itself, which trusts the certificate the dispatcher serves.
func TestDispatcherComposeChecksItsHealth(t *testing.T) {
	compose := readFile(t, "compose.dispatcher.yaml")
	for _, want := range []string{
		"--listen=dispatcher:8443",
		"--cert=/etc/partition/dispatcher.crt\n",
		`test: ["CMD", "/usr/local/bin/partition", "health", "--dispatcher=https://dispatcher:8443", "--cert=/etc/partition/dispatcher.crt", "--timeout=5s"]`,
		"timeout: 10s",
	} {
		if !strings.Contains(compose, want) {
			t.Errorf("compose.dispatcher.yaml lacks %q", want)
		}
	}
}
