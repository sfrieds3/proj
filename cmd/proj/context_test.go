package main

import (
	"strings"
	"testing"
)

func TestContext(t *testing.T) {
	e := newEnv(t, "code/demo-app", "code/demo-lib", "code/demo-bare", "code/other")
	e.write("code/demo-lib/AGENTS.md", "x")
	e.write("code/demo-lib/CLAUDE.md", "x")
	e.write("code/demo-lib/.claude/rules/go.md", "x")
	e.write("code/demo-lib/.pi/APPEND_SYSTEM.md", "x")
	e.write("code/demo-lib/.pi/AGENTS.local.md", "x")
	e.write("code/demo-lib/.agents/skills/demo/SKILL.md", "x")
	e.run("add", "demo", e.path("code/demo-app"))
	e.run("add", "demo", e.path("code/demo-lib"), "-d", "shared library")
	e.run("add", "demo", e.path("code/demo-bare"))

	lib := "- demo-lib: `" + e.path("code/demo-lib") + "` (shared library). "
	for agent, want := range map[string]string{
		"claude": lib + "Read CLAUDE.md, .claude/rules\n",
		"codex":  lib + "Read AGENTS.md. Skills in .agents/skills\n",
		"pi":     lib + "Read AGENTS.md, .pi/AGENTS.local.md, .pi/APPEND_SYSTEM.md. Skills in .agents/skills\n",
	} {
		got := e.run("context", e.path("code/demo-app"), "--agent", agent)
		for _, part := range []string{"You are in `demo-app`.", want, e.path("code/demo-bare") + "`. No instructions file\n"} {
			if !strings.Contains(got, part) {
				t.Errorf("%s: missing %q in:\n%s", agent, part, got)
			}
		}
		if strings.Contains(got, "- demo-app:") {
			t.Errorf("%s: lists the current repo:\n%s", agent, got)
		}
	}
	got := e.run("context", e.path("code/demo-app"), "--agent", "claude", "--event", "SubagentStart")
	if !strings.Contains(got, `"hookEventName": "SubagentStart"`) || !strings.Contains(got, "You are in") {
		t.Errorf("event output: %s", got)
	}
	if got := e.run("context", e.path("code/other"), "--event", "SubagentStart"); got != "" {
		t.Errorf("outside a project: %q", got)
	}
	if got := e.run("context", e.path("code/other")); got != "" {
		t.Errorf("outside a project: %q", got)
	}
	if _, err := e.exec("context", e.path("code/demo-app"), "--agent", "nope"); err == nil {
		t.Error("unknown agent accepted")
	}
}
