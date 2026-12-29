// Package view builds the per-project folders: symlinks to the repos and an
// AGENTS.md listing them by relative path.
package view

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/sfrieds3/proj/internal/project"
)

const (
	start     = "<!-- proj:start -->"
	end       = "<!-- proj:end -->"
	stateName = ".proj-links.json"
)

var block = regexp.MustCompile(`(?s)` + start + `.*?` + end + `\n?`)

// Plan is a checked sync that has not changed anything yet.
type Plan struct {
	dir      string
	projects []project.Project
	made     map[string]string // links earlier runs made
	wanted   map[string]string // "project/repo" -> target
}

func ours(link, target string) bool {
	got, err := os.Readlink(link)
	return err == nil && target != "" && got == target
}

// New checks that projects can be built under dir without replacing anything
// proj did not make.
func New(dir string, projects []project.Project) (Plan, error) {
	p := Plan{dir: dir, projects: projects, made: map[string]string{}, wanted: map[string]string{}}
	data, err := os.ReadFile(filepath.Join(dir, stateName))
	if err == nil {
		err = json.Unmarshal(data, &p.made)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return p, fmt.Errorf("%s: %w", filepath.Join(dir, stateName), err)
	}
	for name := range p.made {
		if !filepath.IsLocal(name) {
			return p, fmt.Errorf("%s: %q is outside %s", filepath.Join(dir, stateName), name, dir)
		}
	}
	for _, proj := range projects {
		folder := filepath.Join(dir, proj.Name)
		if info, err := os.Lstat(folder); err == nil && !info.IsDir() {
			return p, fmt.Errorf("%s is not a folder", folder)
		}
		for _, repo := range proj.Repos {
			name := filepath.Join(proj.Name, repo.Name)
			link := filepath.Join(dir, name)
			if _, err := os.Lstat(link); err == nil && !ours(link, p.made[name]) && !ours(link, repo.Path) {
				return p, fmt.Errorf("%s exists and was not made by proj", link)
			}
			p.wanted[name] = repo.Path
		}
	}
	return p, nil
}

func (p Plan) save(links map[string]string) error {
	data, err := json.MarshalIndent(links, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(p.dir, stateName), append(data, '\n'), 0o644)
}

// Apply makes the folders match the plan.
func (p Plan) Apply() error {
	if len(p.wanted) == 0 && len(p.made) == 0 {
		return nil
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	// Record old and new first, so an interrupted run can still be cleaned up.
	all := maps.Clone(p.made)
	maps.Copy(all, p.wanted)
	if err := p.save(all); err != nil {
		return err
	}
	folders := map[string]*project.Project{}
	for name, target := range p.made {
		link := filepath.Join(p.dir, name)
		folders[filepath.Dir(link)] = nil
		if p.wanted[name] != target && ours(link, target) {
			if err := os.Remove(link); err != nil {
				return err
			}
		}
	}
	for i, proj := range p.projects {
		if len(proj.Repos) == 0 {
			continue
		}
		folder := filepath.Join(p.dir, proj.Name)
		folders[folder] = &p.projects[i]
		if err := os.MkdirAll(folder, 0o755); err != nil {
			return err
		}
		for _, repo := range proj.Repos {
			link := filepath.Join(folder, repo.Name)
			if ours(link, repo.Path) {
				continue
			}
			if err := os.Symlink(repo.Path, link); err != nil {
				return err
			}
		}
	}
	for _, folder := range slices.Sorted(maps.Keys(folders)) {
		if info, err := os.Lstat(folder); err != nil || !info.IsDir() || folder == p.dir {
			continue
		}
		if err := writeAgents(folder, folders[folder]); err != nil {
			return err
		}
		if left, err := os.ReadDir(folder); err == nil && len(left) == 0 {
			if err := os.Remove(folder); err != nil {
				return err
			}
		}
	}
	return p.save(p.wanted)
}

func agents(p project.Project) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n## Project: %s\n\n", start, p.Name)
	if p.Description != "" {
		fmt.Fprintf(&b, "%s\n\n", p.Description)
	}
	b.WriteString("The folders here are symlinks to the repos. Include the folder in the path when searching, since search tools skip symlinks they find on their own. Read a repo's instructions before working in it.\n\n")
	for _, repo := range p.Repos {
		// The trailing slash makes tools such as find follow the link.
		fmt.Fprintf(&b, "- %s: `./%s/`", repo.Name, repo.Name)
		if repo.Description != "" {
			fmt.Fprintf(&b, ": %s", repo.Description)
		}
		if repo.Instructions != "" {
			fmt.Fprintf(&b, " (instructions: `./%s/%s`)", repo.Name, filepath.Base(repo.Instructions))
		}
		b.WriteString("\n")
	}
	b.WriteString(end + "\n")
	return b.String()
}

// writeAgents replaces our block in AGENTS.md and keeps the rest. A nil
// project removes the block.
func writeAgents(folder string, p *project.Project) error {
	path := filepath.Join(folder, "AGENTS.md")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	old, text := string(data), ""
	if p != nil {
		text = agents(*p)
	}
	var updated string
	switch at := block.FindStringIndex(old); {
	case at != nil:
		updated = old[:at[0]] + text + old[at[1]:]
	case text == "":
		return nil
	case strings.TrimSpace(old) == "":
		updated = text
	default:
		updated = strings.TrimRight(old, "\n") + "\n\n" + text
	}
	switch {
	case strings.TrimSpace(updated) == "":
		return os.Remove(path)
	case updated != old:
		return os.WriteFile(path, []byte(updated), 0o644)
	}
	return nil
}
