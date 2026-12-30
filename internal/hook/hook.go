// Package hook makes coding agents run `proj context` when a session starts.
package hook

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

//go:embed proj.ts
var extension []byte

const marker = "// Written by `proj hook`."

// Options picks which agents to set up. With none it is all of them.
type Options struct {
	Claude, Codex, Pi bool
}

type change struct {
	path, status string
	content      []byte // nil when there is nothing to write
}

// Install sets up each agent. It checks every file before writing to any.
func Install(out io.Writer, o Options) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := func(env, fallback string) string {
		if set := os.Getenv(env); set != "" {
			return set
		}
		return filepath.Join(home, fallback)
	}
	all := !o.Claude && !o.Codex && !o.Pi
	var changes []change
	add := func(c change, err error) error {
		changes = append(changes, c)
		return err
	}
	if o.Claude || all {
		if err := add(settings(filepath.Join(dir("CLAUDE_CONFIG_DIR", ".claude"), "settings.json"), "claude", "SessionStart", "SubagentStart")); err != nil {
			return err
		}
	}
	if o.Codex || all {
		if err := add(settings(filepath.Join(dir("CODEX_HOME", ".codex"), "hooks.json"), "codex", "SessionStart")); err != nil {
			return err
		}
	}
	if o.Pi || all {
		if err := add(piExtension(filepath.Join(dir("PI_CODING_AGENT_DIR", ".pi/agent"), "extensions", "proj.ts"))); err != nil {
			return err
		}
	}
	for _, c := range changes {
		if c.content != nil {
			if err := write(c.path, c.content); err != nil {
				return err
			}
		}
		fmt.Fprintf(out, "%s: %s\n", c.status, c.path)
	}
	return nil
}

// settings adds a hook per event to a JSON settings file, keeping the rest of
// it in the order it was written.
func settings(path, agent string, events ...string) (change, error) {
	c := change{path: path, status: "already installed"}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return c, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}")
	}
	if !json.Valid(data) || !gjson.ParseBytes(data).IsObject() {
		return c, fmt.Errorf("%s is not a JSON object", path)
	}
	added := false
	for _, event := range events {
		command := "proj context --agent " + agent
		if event != "SessionStart" {
			command += " --event " + event
		}
		if installed(data, event, command) {
			continue
		}
		entry := fmt.Sprintf(`{"hooks":[{"type":"command","command":"/bin/sh -c '%s 2>/dev/null || true'","timeout":5}]}`, command)
		if data, err = sjson.SetRawBytes(data, "hooks."+event+".-1", []byte(entry)); err != nil {
			return c, fmt.Errorf("%s: %w", path, err)
		}
		added = true
	}
	if !added {
		return c, nil
	}
	var indented bytes.Buffer
	if err := json.Indent(&indented, bytes.TrimSpace(data), "", "  "); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	indented.WriteByte('\n')
	c.status, c.content = "installed", indented.Bytes()
	return c, nil
}

func installed(data []byte, event, command string) bool {
	for _, group := range gjson.GetBytes(data, "hooks."+event+".#.hooks.#.command").Array() {
		for _, existing := range group.Array() {
			if strings.Contains(existing.String(), command) {
				return true
			}
		}
	}
	return false
}

func piExtension(path string) (change, error) {
	c := change{path: path, status: "installed", content: extension}
	old, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return c, err
	case bytes.Equal(old, extension):
		c.status, c.content = "already installed", nil
	case bytes.HasPrefix(old, []byte(marker)):
		c.status = "updated"
	default:
		return c, fmt.Errorf("%s was not written by proj; move it aside", path)
	}
	return c, nil
}

// write replaces a file in one step, through any link to it, keeping its mode.
func write(path string, content []byte) error {
	mode := fs.FileMode(0o644)
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".proj-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(content)
	if err := errors.Join(err, tmp.Chmod(mode), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
