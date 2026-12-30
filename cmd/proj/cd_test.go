package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPath(t *testing.T) {
	e := newEnv(t, "code/demo-app", "code/demo-lib")
	e.run("add", "demo", e.path("code/demo-app"), e.path("code/demo-lib"))
	e.run("add", "other", e.path("code/demo-lib"))
	e.mkdir("elsewhere")

	for _, tc := range []struct {
		from string
		args []string
		want string
	}{
		{"", []string{"demo"}, "projects/demo"},
		{"", []string{"demo", "demo-lib"}, "code/demo-lib"},
		{"code/demo-app", nil, "projects/demo"},
		{"projects/other", nil, "projects/other"},
		{"elsewhere", nil, "projects"},
	} {
		t.Chdir(e.path(tc.from))
		if got := e.run(append([]string{"path"}, tc.args...)...); got != e.path(tc.want)+"\n" {
			t.Errorf("path %v from %q = %q, want %s", tc.args, tc.from, got, tc.want)
		}
	}

	t.Chdir(e.path("code/demo-lib"))
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"path"}, "demo, other"},
		{[]string{"path", "nope"}, `no project "nope"`},
		{[]string{"path", "demo", "nope"}, `no repo "nope"`},
		{[]string{"cd", "demo"}, "proj init"},
	} {
		out, err := e.exec(tc.args...)
		if err == nil || !strings.Contains(err.Error(), tc.want) || out != "" {
			t.Errorf("%v = %q, %v; want error containing %q", tc.args, out, err, tc.want)
		}
	}
}

// The printed function is run by each shell against a freshly built binary.
func TestShellFunction(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "proj")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	e := newEnv(t, "code/demo app")
	e.run("add", "demo", e.path("code/demo app"))
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))

	for shell, load := range map[string]string{
		"bash": `eval "$(proj init bash)"; set -u`,
		"zsh":  `eval "$(proj init zsh)"; set -u`,
		"fish": `proj init fish | source`,
	} {
		t.Run(shell, func(t *testing.T) {
			if _, err := exec.LookPath(shell); err != nil {
				t.Skip(shell + " is not installed")
			}
			script := load + `
proj cd demo "demo app"; pwd
proj cd nope; pwd
proj cd --help >/dev/null; pwd
proj cd demo; pwd
proj list`
			// Skip startup files, which could put another proj on PATH.
			flag := map[string]string{"bash": "--norc", "zsh": "-f", "fish": "--no-config"}[shell]
			cmd := exec.Command(shell, flag, "-c", script)
			cmd.Dir = e.home
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			repo := e.path("code/demo app")
			want := strings.Join([]string{repo, repo, repo, e.path("projects/demo"), "demo (1)", ""}, "\n")
			if string(out) != want {
				t.Errorf("got %q, want %q", out, want)
			}
		})
	}
}
