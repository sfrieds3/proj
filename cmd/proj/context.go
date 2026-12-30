package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/sfrieds3/proj/internal/project"
)

// harness is what one agent reads from a repo.
type harness struct {
	preferred []string // all that exist
	fallback  []string // if none do, the first that exists
	extra     []string // all that exist, on top of the above
	skills    []string
}

var harnesses = map[string]harness{
	"claude": {
		preferred: []string{"CLAUDE.md", ".claude/CLAUDE.md", "CLAUDE.local.md"},
		fallback:  []string{"AGENTS.md"},
		extra:     []string{".claude/rules"},
		skills:    []string{".claude/skills"},
	},
	"codex": {
		fallback: []string{"AGENTS.override.md", "AGENTS.md"},
		skills:   []string{".agents/skills", ".codex/skills"},
	},
	"pi": {
		fallback: []string{"AGENTS.override.md", "AGENTS.md", "CLAUDE.md"},
		extra:    []string{".pi/AGENTS.md", ".pi/AGENTS.local.md", ".pi/APPEND_SYSTEM.md"},
		skills:   []string{".pi/skills", ".agents/skills"},
	},
}

func exists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

func present(dir string, names []string) []string {
	var found []string
	for _, name := range names {
		if exists(dir, name) {
			found = append(found, name)
		}
	}
	return found
}

// files lists, relative to dir, what the harness should read and where the
// repo's skills are.
func (h harness) files(dir string) (read, skills []string) {
	read = present(dir, h.preferred)
	if len(read) == 0 {
		if found := present(dir, h.fallback); len(found) > 0 {
			read = found[:1]
		}
	}
	return append(read, present(dir, h.extra)...), present(dir, h.skills)
}

// context prints what an agent starting at path should know about the other
// repos in its projects. Outside a project it prints nothing.
func (a *app) context(out io.Writer, path, agent string) error {
	h, ok := harnesses[agent]
	if !ok {
		return fmt.Errorf("unknown agent %q: use claude, codex or pi", agent)
	}
	projects, err := a.containing(path)
	if err != nil {
		return err
	}
	for i, p := range projects {
		if i > 0 {
			fmt.Fprintln(out)
		}
		printContext(out, p, h)
	}
	return nil
}

func printContext(out io.Writer, p project.Project, h harness) {
	fmt.Fprintf(out, "## Project: %s\n\n", p.Name)
	if p.Description != "" {
		fmt.Fprintf(out, "%s\n\n", p.Description)
	}
	var current []string
	for _, repo := range p.Repos {
		if repo.Current {
			current = append(current, "`"+repo.Name+"`")
		}
	}
	if len(current) > 0 {
		fmt.Fprintf(out, "You are in %s. Other repos in this project:\n\n", strings.Join(current, " and "))
	} else {
		fmt.Fprint(out, "Repos in this project:\n\n")
	}
	for _, repo := range p.Repos {
		if repo.Current {
			continue
		}
		fmt.Fprintf(out, "- %s: `%s`", repo.Name, repo.Path)
		if repo.Description != "" {
			fmt.Fprintf(out, " (%s)", repo.Description)
		}
		read, skills := h.files(repo.Path)
		if len(read) > 0 {
			fmt.Fprintf(out, ". Read %s", strings.Join(read, ", "))
		} else {
			fmt.Fprint(out, ". No instructions file")
		}
		if len(skills) > 0 {
			fmt.Fprintf(out, ". Skills in %s", strings.Join(skills, ", "))
		}
		fmt.Fprintln(out)
	}
	fmt.Fprintln(out, "\nBefore reading code in or changing another repo, read the files listed for it (paths are relative to that repo). They apply only to that repo.")
}
