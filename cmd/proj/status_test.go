package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func (e env) git(dir string, args ...string) {
	e.t.Helper()
	args = append([]string{"-C", e.path(dir), "-c", "user.name=demo", "-c", "user.email=demo@example.com"}, args...)
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		e.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (e env) initRepo(dir string) {
	e.t.Helper()
	e.mkdir(dir)
	e.git(dir, "init", "-q", "-b", "main")
	e.git(dir, "commit", "-q", "--allow-empty", "-m", "init")
}

func (e env) status(args ...string) []projectStatus {
	e.t.Helper()
	var got []projectStatus
	if err := json.Unmarshal([]byte(e.run(append([]string{"status", "--json"}, args...)...)), &got); err != nil {
		e.t.Fatal(err)
	}
	return got
}

// fakeRepos puts only git and a `repos` script with this body on PATH.
func (e env) fakeRepos(script string) {
	e.t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		e.t.Fatal(err)
	}
	e.mkdir("bin")
	if err := os.Symlink(gitPath, e.path("bin/git")); err != nil {
		e.t.Fatal(err)
	}
	if script != "" {
		e.write("bin/repos", "#!/bin/sh\n"+script)
		if err := os.Chmod(e.path("bin/repos"), 0o755); err != nil {
			e.t.Fatal(err)
		}
	}
	e.t.Setenv("PATH", e.path("bin"))
}

func TestStatus(t *testing.T) {
	e := newEnv(t)
	e.initRepo("code/demo-app")
	e.git("code", "clone", "-q", "demo-app", "demo-lib")
	e.git("code/demo-lib", "commit", "-q", "--allow-empty", "-m", "local")
	e.git("code/demo-app", "commit", "-q", "--allow-empty", "-m", "remote")
	e.git("code/demo-lib", "fetch", "-q")
	e.write("code/demo-lib/new/one", "1")
	e.write("code/demo-lib/new/two", "2")
	e.write("code/demo-lib/staged", "3")
	e.git("code/demo-lib", "add", "staged")
	e.git("code/demo-lib", "mv", "staged", "moved")
	e.git("code/demo-app", "worktree", "add", "-q", e.path("elsewhere"))
	e.mkdir("code/notes")
	e.run("add", "demo", e.path("code/demo-app"), e.path("code/demo-lib"), e.path("code/notes"))

	// A stale timestamp makes a plain git status rewrite the index.
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(e.path("code/demo-lib/moved"), old, old); err != nil {
		t.Fatal(err)
	}
	index := e.read("code/demo-lib/.git/index")
	repos := e.status("demo")[0].Repos
	app, lib, notes := repos[0], repos[1], repos[2]
	if app.Branch != "main" || *app.Dirty != 0 || app.Ahead != nil || app.Worktrees != 2 {
		t.Fatalf("app: %+v", app)
	}
	if lib.Branch != "main" || *lib.Dirty != 3 || *lib.Ahead != 1 || *lib.Behind != 1 || lib.Worktrees != 1 {
		t.Fatalf("lib: %+v", lib)
	}
	if notes.Error == "" || notes.Dirty != nil {
		t.Fatalf("notes: %+v", notes)
	}
	out := e.run("status", "demo")
	for _, want := range []string{"3 dirty", "ahead 1 behind 1", "no upstream", "2 worktrees", "error: not a git repository"} {
		if !strings.Contains(out, want) {
			t.Fatalf("status lacks %q:\n%s", want, out)
		}
	}
	if lines := strings.Count(out, "\n"); lines != 3 {
		t.Fatalf("want one line per repo:\n%s", out)
	}
	if e.read("code/demo-lib/.git/index") != index {
		t.Fatal("status wrote the index")
	}

	// Without a project: the ones holding the current directory.
	t.Chdir(e.path("elsewhere"))
	if got := e.status(); len(got) != 1 || got[0].Name != "demo" {
		t.Fatalf("status here: %+v", got)
	}
	t.Chdir(e.home)
	out, err := e.exec("status", "--json")
	if !errors.Is(err, errNone) || strings.TrimSpace(out) != "[]" {
		t.Fatalf("status outside: %q %v", out, err)
	}
}

func TestStatusSync(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"demo-app", "demo-lib", "demo-web", "demo-cli"} {
		e.initRepo("code/" + name)
	}
	if err := os.Symlink(e.path("code/demo-app"), e.path("app-link")); err != nil {
		t.Fatal(err)
	}
	e.run("add", "demo", e.path("code/demo-app"), e.path("code/demo-lib"), e.path("code/demo-web"), e.path("code/demo-cli"))
	// status exits 1 while printing JSON; "other" must never be probed.
	e.fakeRepos(`case "$1 $2" in
"list --json") echo '[{"name":"app","local":"` + e.path("app-link") + `"},
  {"name":"lib","local":"` + e.path("code/demo-lib") + `"},
  {"name":"web","local":"` + e.path("code/demo-web") + `"},
  {"name":"other","local":"/nowhere"}]' ;;
"status app") echo '[{"name":"app","state":"in_sync","blockers":[],"branches":[]}]' ;;
"status lib") echo '[{"name":"lib","state":"pending","blockers":[],"branches":[{"name":"main","blockers":[],
  "checkouts":[{"name":"box","ahead":0,"behind":2,"dirty":false,"error":""}]}]}]' ;;
"status web") echo '[{"name":"web","state":"blocked","blockers":[],"branches":[{"name":"main","blockers":["diverged"],
  "checkouts":[{"name":"box","ahead":1,"behind":2,"dirty":false,"error":""}]}]}]'; exit 1 ;;
*) exit 9 ;;
esac
`)
	var got []string
	for _, r := range e.status("demo", "--sync")[0].Repos {
		got = append(got, r.Sync.String())
	}
	want := []string{"in sync", "pending: main box behind 2", "blocked: main: diverged (+2 more)", "not managed"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("sync: %q", got)
	}
	if out := e.run("status", "demo", "--sync"); !strings.Contains(out, "pending: main box behind 2") {
		t.Fatalf("status:\n%s", out)
	}
}

func TestStatusSyncWithoutUsableRepos(t *testing.T) {
	for name, c := range map[string]struct{ script, want string }{
		"missing": {"", "not on PATH"},
		"old":     {"printf 'repos synchronizes\\n\\nUsage:\\n  repos list\\n' >&2\nexit 2\n", "needs a newer repos"},
		"failing": {"echo 'repos: bad config' >&2\nexit 2\n", "bad config"},
		"text":    {"echo demo\n", "expected JSON"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.initRepo("demo-app")
			e.run("add", "demo", e.path("demo-app"))
			e.fakeRepos(c.script)
			e.fails(c.want, "status", "demo", "--sync")
			if out := e.run("status", "demo"); !strings.HasPrefix(out, "demo-app ") {
				t.Fatalf("plain status: %q", out)
			}
		})
	}
}
