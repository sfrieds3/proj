package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sfrieds3/proj/internal/project"
)

type env struct {
	t    *testing.T
	home string
}

func newEnv(t *testing.T, repos ...string) env {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	e := env{t, home}
	for _, repo := range repos {
		e.mkdir(repo + "/.git")
	}
	return e
}

func (e env) path(rel string) string { return filepath.Join(e.home, rel) }

func (e env) mkdir(rel string) {
	e.t.Helper()
	if err := os.MkdirAll(e.path(rel), 0o755); err != nil {
		e.t.Fatal(err)
	}
}

func (e env) write(rel, text string) {
	e.t.Helper()
	e.mkdir(filepath.Dir(rel))
	if err := os.WriteFile(e.path(rel), []byte(text), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e env) read(rel string) string {
	e.t.Helper()
	data, err := os.ReadFile(e.path(rel))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(data)
}

func (e env) exists(rel string) bool {
	_, err := os.Lstat(e.path(rel))
	return err == nil
}

func (e env) exec(args ...string) (string, error) {
	cmd := root()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func (e env) run(args ...string) string {
	e.t.Helper()
	out, err := e.exec(args...)
	if err != nil {
		e.t.Fatalf("proj %s: %v", strings.Join(args, " "), err)
	}
	return out
}

func (e env) fails(want string, args ...string) {
	e.t.Helper()
	if _, err := e.exec(args...); err == nil || !strings.Contains(err.Error(), want) {
		e.t.Fatalf("proj %s: got %v, want %q", strings.Join(args, " "), err, want)
	}
}

const file = ".config/proj/projects/demo.toml"

func TestAddAndRemoveKeepComments(t *testing.T) {
	e := newEnv(t, "code/demo-app", "code/demo-lib")
	e.write("code/demo-app/AGENTS.md", "app notes\n")
	e.write(file, "# about demo\ndescription = \"Demo\"\n")
	e.run("add", "demo", e.path("code/demo-app"), "-d", "the app")
	e.write(file, e.read(file)+"\n# about the lib\n[[repos]]\npath = \"~/code/demo-lib\"\n")
	e.run("sync")
	if got := e.read(file); !strings.Contains(got, `path = "~/code/demo-app"`) {
		t.Fatalf("path not abbreviated:\n%s", got)
	}
	agents := e.read("projects/demo/AGENTS.md")
	for _, want := range []string{"Demo", "`./demo-app/`: the app (instructions: `./demo-app/AGENTS.md`)", "`./demo-lib/`"} {
		if !strings.Contains(agents, want) {
			t.Fatalf("AGENTS.md lacks %q:\n%s", want, agents)
		}
	}
	if strings.Contains(agents, e.path("code")) {
		t.Fatalf("AGENTS.md has absolute paths:\n%s", agents)
	}

	e.run("remove", "demo", "demo-app")
	got := e.read(file)
	if strings.Contains(got, "demo-app") || !strings.Contains(got, "# about demo") || !strings.Contains(got, "# about the lib") {
		t.Fatalf("unexpected file:\n%s", got)
	}
	if e.exists("projects/demo/demo-app") || !e.exists("projects/demo/demo-lib") {
		t.Fatal("links not updated")
	}

	e.run("remove", "demo")
	if e.exists(file) || e.exists("projects/demo") {
		t.Fatal("project not removed")
	}
}

func TestWildcard(t *testing.T) {
	e := newEnv(t, "code/group/demo-app", "code/group/.hidden")
	e.mkdir("code/group/notes")
	e.run("add", "demo", e.path("code/group/*"))
	var p project.Project
	if err := json.Unmarshal([]byte(e.run("show", "demo", "--json")), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Repos) != 1 || p.Repos[0].Name != "demo-app" {
		t.Fatalf("repos: %+v", p.Repos)
	}
	e.fails("wildcard", "remove", "demo", "demo-app")
	e.run("remove", "demo", e.path("code/group/*"))
}

func TestWildcardExclude(t *testing.T) {
	e := newEnv(t, "code/group/demo-app", "code/group/demo-lib", "code/group/demo-lib-v2")
	const group = "[[repos]]\npath = \"~/code/group/*\"\n"
	e.write(file, group)
	e.run("sync")
	if !e.exists("projects/demo/demo-lib") {
		t.Fatal("missing initial link")
	}

	e.write(file, group+`exclude = ["demo-lib", "demo-app"]

[[repos]]
path = "~/code/group/demo-app"
name = "app"
`)
	e.run("sync")
	if e.exists("projects/demo/demo-lib") || e.exists("projects/demo/demo-app") {
		t.Fatal("excluded wildcard links still present")
	}
	if !e.exists("projects/demo/app") || !e.exists("projects/demo/demo-lib-v2") {
		t.Fatal("exclusion affected a separate entry or a longer name")
	}
}

func TestExcludeRequiresWildcard(t *testing.T) {
	e := newEnv(t, "code/demo-app")
	e.write(file, "[[repos]]\npath = \"~/code/demo-app\"\nexclude = [\"demo-app\"]\n")
	e.fails("wildcard", "sync")
}

func TestRefusalsChangeNothing(t *testing.T) {
	e := newEnv(t, "a/demo-app", "b/demo-app")
	e.run("add", "demo", e.path("a/demo-app"))
	before := e.read(file)
	e.fails("both called", "add", "demo", e.path("b/demo-app"))
	e.mkdir("projects/demo/other")
	e.fails("not made by proj", "add", "demo", e.path("b/demo-app"), "--name", "other")
	if e.read(file) != before {
		t.Fatal("project file changed")
	}
	e.fails("invalid project name", "add", "../x", e.path("a/demo-app"))
}

func TestSyncLeavesForeignLinksAndNotes(t *testing.T) {
	e := newEnv(t, "code/demo-app")
	e.mkdir("projects/mine")
	if err := os.Symlink(e.path("code/demo-app"), e.path("projects/mine/handmade")); err != nil {
		t.Fatal(err)
	}
	e.run("add", "demo", e.path("code/demo-app"))
	e.write("projects/demo/AGENTS.md", "my notes\n\n"+e.read("projects/demo/AGENTS.md"))
	e.run("remove", "demo")
	if !e.exists("projects/mine/handmade") {
		t.Fatal("removed a foreign link")
	}
	if got := e.read("projects/demo/AGENTS.md"); got != "my notes\n\n" {
		t.Fatalf("notes: %q", got)
	}
}

func TestWhich(t *testing.T) {
	e := newEnv(t, "code/demo-app/sub", "code/demo-lib", "code/other")
	app := e.path("code/demo-app")
	e.mkdir("code/demo-app/sub")
	e.run("add", "demo", app, e.path("code/demo-lib"))

	for _, path := range []string{app, app + "/sub", e.path("projects/demo"), e.path("projects/demo/demo-app")} {
		if out := e.run("which", path); !strings.HasPrefix(out, "demo ") {
			t.Fatalf("which %s: %q", path, out)
		}
	}
	out, err := e.exec("which", e.path("code/other"), "--json")
	if !errors.Is(err, errNone) || strings.TrimSpace(out) != "[]" {
		t.Fatalf("which other: %q %v", out, err)
	}
}

func TestWhichFromWorktreeElsewhere(t *testing.T) {
	e := newEnv(t)
	for _, args := range [][]string{
		{"init", "-q", e.path("demo-app")},
		{"-C", e.path("demo-app"), "-c", "user.name=demo", "-c", "user.email=demo@example.com", "commit", "-q", "--allow-empty", "-m", "init"},
		{"-C", e.path("demo-app"), "worktree", "add", "-q", e.path("elsewhere")},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	e.run("add", "demo", e.path("demo-app"))
	if out := e.run("which", e.path("elsewhere")); !strings.Contains(out, "* demo-app") {
		t.Fatalf("which: %q", out)
	}
}

func TestRemoveRejectsPathsAsProjectNames(t *testing.T) {
	e := newEnv(t)
	e.write(".config/proj/config.toml", "")
	e.fails("invalid project name", "remove", "../config")
	if !e.exists(".config/proj/config.toml") {
		t.Fatal("removed a file outside projects/")
	}
}
