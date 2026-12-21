package scaffold

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the repository")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func runCommand(t *testing.T, dir string, timeout time.Duration, name string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = dir
	command.Env = append(os.Environ(), "GOPROXY=off", "GOFLAGS=-mod=mod")
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("%s %v timed out", name, args)
	}
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, output)
	}
	return string(output)
}

func TestProjectEndToEnd(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mysite")
	err := StartProject(ProjectOptions{
		Dir:            dir,
		Name:           "mysite",
		Module:         "example.com/mysite",
		ReplaceFoundry: repoRoot(t),
	})
	if err != nil {
		t.Fatalf("StartProject: %v", err)
	}

	goMod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"module example.com/mysite", "replace github.com/rroblf01/foundry/v3"} {
		if !strings.Contains(string(goMod), want) {
			t.Errorf("go.mod missing %q:\n%s", want, goMod)
		}
	}

	gitignore, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gitignore), "/mysite") {
		t.Errorf(".gitignore missing project binary:\n%s", gitignore)
	}
	runCommand(t, dir, 120*time.Second, "go", "build", "./...")
	check := runCommand(t, dir, 120*time.Second, "go", "run", ".", "check")
	if !strings.Contains(check, "no issues") {
		t.Errorf("check output = %q", check)
	}
	migrate := runCommand(t, dir, 120*time.Second, "go", "run", ".", "migrate")
	if !strings.Contains(migrate, "blog.0001_initial") {
		t.Errorf("migrate output = %q", migrate)
	}
	count := runCommand(t, dir, 120*time.Second, "go", "run", ".", "shell", "-c", "Post.Objects.Count()")
	if strings.TrimSpace(count) != "0" {
		t.Errorf("shell output = %q", count)
	}
	superuser := runCommand(t, dir, 120*time.Second, "go", "run", ".", "createsuperuser",
		"--username", "admin", "--email", "admin@example.com", "--password", "admin")
	if !strings.Contains(superuser, "created") {
		t.Errorf("createsuperuser output = %q", superuser)
	}

	// A second run of migrate is a no-op.
	again := runCommand(t, dir, 120*time.Second, "go", "run", ".", "migrate")
	if !strings.Contains(again, "No migrations") {
		t.Errorf("second migrate = %q", again)
	}

	binary := filepath.Join(dir, "mysite")
	runCommand(t, dir, 120*time.Second, "go", "build", "-o", binary, ".")
	port := freePort(t)
	process := exec.Command(binary, "runserver", "127.0.0.1:"+port)
	process.Dir = dir
	process.Stdout = io.Discard
	process.Stderr = io.Discard
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = process.Process.Kill()
		_, _ = process.Process.Wait()
	})
	url := "http://127.0.0.1:" + port + "/blog/"
	body := waitFor(t, url, 10*time.Second)
	if !strings.Contains(body, "Blog") {
		t.Errorf("home page = %q", body)
	}
}

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func waitFor(t *testing.T, url string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last error
	for time.Now().Before(deadline) {
		response, err := http.Get(url)
		if err == nil {
			defer response.Body.Close()
			body, _ := io.ReadAll(response.Body)
			if response.StatusCode == http.StatusOK {
				return string(body)
			}
			last = fmt.Errorf("status %d", response.StatusCode)
		} else {
			last = err
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("server did not answer: %v", last)
	return ""
}

func TestStartApp(t *testing.T) {
	dir := t.TempDir()
	if err := StartProject(ProjectOptions{Dir: dir, Name: "site", Module: "example.com/site", ReplaceFoundry: repoRoot(t)}); err != nil {
		t.Fatal(err)
	}
	if err := StartApp(AppOptions{ProjectDir: dir, Name: "polls", Module: "example.com/site"}); err != nil {
		t.Fatalf("StartApp: %v", err)
	}
	for _, relative := range []string{"polls/apps.go", "polls/models.go", "polls/urls.go", "polls/migrations/doc.go"} {
		if _, err := os.Stat(filepath.Join(dir, relative)); err != nil {
			t.Errorf("missing %s", relative)
		}
	}
	appsGo, err := os.ReadFile(filepath.Join(dir, "polls", "apps.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(appsGo), `_ "example.com/site/polls/migrations"`) {
		t.Errorf("polls/apps.go does not link migrations:\n%s", appsGo)
	}
	modelsGo, err := os.ReadFile(filepath.Join(dir, "polls", "models.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(modelsGo), "foundry.Register[Item]()") {
		t.Errorf("polls/models.go lacks a model registration hint:\n%s", modelsGo)
	}
	readme, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(readme), "8000/ for the blog") {
		t.Errorf("README advertises missing root blog URL:\n%s", readme)
	}
	runCommand(t, dir, 120*time.Second, "go", "build", "./...")
}

func TestStartAppRequiresGoMod(t *testing.T) {
	if err := StartApp(AppOptions{ProjectDir: t.TempDir(), Name: "polls"}); err == nil {
		t.Fatal("StartApp accepted a directory without go.mod")
	}
}

func TestStartAppCRUDGeneratesWorkingProject(t *testing.T) {
	dir := t.TempDir()
	if err := StartProject(ProjectOptions{Dir: dir, Name: "site", Module: "example.com/site", ReplaceFoundry: repoRoot(t)}); err != nil {
		t.Fatal(err)
	}
	if err := StartApp(AppOptions{ProjectDir: dir, Name: "items", Module: "example.com/site", CRUD: true}); err != nil {
		t.Fatalf("StartApp CRUD: %v", err)
	}
	for _, relative := range []string{
		"items/models.go", "items/urls.go", "items/admin.go", "items/migrations/0001_initial.go",
		"items/templates/items/list.html", "items/templates/items/detail.html",
		"items/templates/items/form.html", "items/templates/items/confirm_delete.html",
		"items/static/items/crud.css",
	} {
		if _, err := os.Stat(filepath.Join(dir, relative)); err != nil {
			t.Errorf("missing %s", relative)
		}
	}
	settings, err := os.ReadFile(filepath.Join(dir, "settings.go"))
	if err != nil {
		t.Fatal(err)
	}
	urls, err := os.ReadFile(filepath.Join(dir, "urls.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(settings), `"example.com/site/items"`) {
		t.Errorf("settings.go was not wired:\n%s", settings)
	}
	if !strings.Contains(string(urls), `"example.com/site/items"`) ||
		!strings.Contains(string(urls), `foundry.Include("items/", items.URLs)`) {
		t.Errorf("urls.go was not wired:\n%s", urls)
	}
	runCommand(t, dir, 120*time.Second, "go", "vet", "-tags", "production", "./...")
	runCommand(t, dir, 120*time.Second, "go", "build", "./...")
	check := runCommand(t, dir, 120*time.Second, "go", "run", ".", "check")
	if !strings.Contains(check, "no issues") {
		t.Errorf("check output = %q", check)
	}
	migrate := runCommand(t, dir, 120*time.Second, "go", "run", ".", "migrate")
	if !strings.Contains(migrate, "items.0001_initial") {
		t.Errorf("migrate output = %q", migrate)
	}
	binary := filepath.Join(dir, "site-prod")
	runCommand(t, dir, 120*time.Second, "go", "build", "-trimpath", "-tags", "production", "-o", binary, ".")
	port := freePort(t)
	process := exec.Command(binary, "serve", "--addr", "127.0.0.1:"+port)
	process.Dir = dir
	process.Env = append(os.Environ(),
		"FOUNDRY_DEBUG=false",
		"FOUNDRY_SECRET_KEY=0123456789abcdef0123456789abcdef0123456789abcdef",
		"FOUNDRY_ALLOWED_HOSTS=127.0.0.1,localhost",
	)
	process.Stdout = io.Discard
	process.Stderr = io.Discard
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = process.Process.Kill()
		_, _ = process.Process.Wait()
	})
	base := "http://127.0.0.1:" + port
	waitFor(t, base+"/readyz", 10*time.Second)
	for _, target := range []string{"/healthz", "/items/", "/items/add/"} {
		body := waitFor(t, base+target, 10*time.Second)
		if target == "/items/add/" && !strings.Contains(body, `name="Title"`) {
			t.Errorf("add form body = %q", body)
		}
		if target == "/items/" && !strings.Contains(body, "items items") {
			t.Errorf("list body = %q", body)
		}
	}
}
