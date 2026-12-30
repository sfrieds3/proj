package hook

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "PI_CODING_AGENT_DIR"} {
		t.Setenv(name, "")
	}
	return home
}

func put(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestInstallKeepsSettings(t *testing.T) {
	home := setup(t)
	real := filepath.Join(home, "dotfiles/settings.json")
	put(t, real, `{"z":1,"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"other"}]}]},"a":2}`, 0o600)
	settings := filepath.Join(home, ".claude/settings.json")
	put(t, filepath.Join(home, ".claude/x"), "", 0o644)
	if err := os.Symlink(real, settings); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Install(io.Discard, Options{}); err != nil {
			t.Fatal(err)
		}
	}
	got := read(t, settings)
	if strings.Count(got, "proj context --agent claude 2") != 1 || strings.Count(got, "--event SubagentStart") != 1 || !strings.Contains(got, `"other"`) {
		t.Errorf("settings:\n%s", got)
	}
	if z, a := strings.Index(got, `"z"`), strings.Index(got, `"a"`); z > a {
		t.Errorf("keys were reordered:\n%s", got)
	}
	if info, err := os.Lstat(settings); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("link was replaced")
	}
	if info, err := os.Stat(real); err != nil || info.Mode().Perm() != 0o600 {
		t.Error("mode changed")
	}
	if !strings.Contains(read(t, filepath.Join(home, ".codex/hooks.json")), "proj context --agent codex") {
		t.Error("no codex hook")
	}
	if read(t, filepath.Join(home, ".pi/agent/extensions/proj.ts")) != string(extension) {
		t.Error("no pi extension")
	}
}

func TestInstallChecksEverythingFirst(t *testing.T) {
	for name, file := range map[string]string{
		"bad JSON":          ".codex/hooks.json",
		"foreign extension": ".pi/agent/extensions/proj.ts",
	} {
		t.Run(name, func(t *testing.T) {
			home := setup(t)
			put(t, filepath.Join(home, file), "mine", 0o644)
			if err := Install(io.Discard, Options{}); err == nil {
				t.Fatal("no error")
			}
			if _, err := os.Stat(filepath.Join(home, ".claude/settings.json")); err == nil {
				t.Error("wrote before checking")
			}
		})
	}
}

func TestExtensionIsUpdatable(t *testing.T) {
	if !strings.HasPrefix(string(extension), marker) {
		t.Fatal("extension lacks the marker")
	}
}
