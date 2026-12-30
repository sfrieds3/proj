// Package project reads and edits project files: one TOML file per project.
package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Entry is one [[repos]] table as written: a path or a wildcard.
type Entry struct {
	Path        string   `toml:"path"`
	Name        string   `toml:"name,omitempty"`
	Exclude     []string `toml:"exclude,omitempty"`
	Description string   `toml:"description,omitempty"`
}

type file struct {
	Description string  `toml:"description,omitempty"`
	Repos       []Entry `toml:"repos,omitempty"`
}

// Repo is a directory an entry resolved to.
type Repo struct {
	Name         string `json:"name"`
	Path         string `json:"path"`
	Description  string `json:"description,omitempty"`
	Instructions string `json:"instructions,omitempty"`
	Current      bool   `json:"current,omitempty"`
}

// Project is a parsed and resolved project file.
type Project struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Dir         string   `json:"dir"`
	Repos       []Repo   `json:"repos"`
	Warnings    []string `json:"warnings,omitempty"`
	Entries     []Entry  `json:"-"`
}

// Store locates the project files and the folders built from them.
type Store struct {
	Config string // holds config.toml and projects/
	Home   string
	Views  string // parent of the per-project folders
}

// Open reads $XDG_CONFIG_HOME/proj (default ~/.config/proj).
func Open() (Store, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Store{}, err
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(base) {
		base = filepath.Join(home, ".config")
	}
	s := Store{Config: filepath.Join(base, "proj"), Home: home, Views: filepath.Join(home, "projects")}
	var config struct {
		Dir string `toml:"dir"`
	}
	path := filepath.Join(s.Config, "config.toml")
	if err := decode(path, &config); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Store{}, err
	}
	if config.Dir != "" {
		s.Views = s.Expand(config.Dir)
		if !filepath.IsAbs(s.Views) {
			return Store{}, fmt.Errorf("%s: dir must be absolute or start with ~", path)
		}
	}
	return s, nil
}

func decode(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return parse(path, data, into)
}

func parse(path string, data []byte, into any) error {
	meta, err := toml.Decode(string(data), into)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return fmt.Errorf("%s: unknown key %q", path, unknown[0])
	}
	return nil
}

// Expand replaces a leading ~ with the home directory and cleans the path.
func (s Store) Expand(path string) string {
	if path == "~" {
		return s.Home
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(s.Home, rest)
	}
	return filepath.Clean(path)
}

// Abbreviate writes a path under home with ~, so files work across machines.
func (s Store) Abbreviate(path string) string {
	if rest, ok := strings.CutPrefix(path, s.Home+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return path
}

// File is the path of a project's file.
func (s Store) File(name string) string {
	return filepath.Join(s.Config, "projects", name+".toml")
}

func checkName(kind, name string) error {
	if !validName.MatchString(name) {
		return fmt.Errorf("invalid %s name %q: use letters, numbers, '.', '_' and '-'", kind, name)
	}
	return nil
}

// Names lists the projects, sorted.
func (s Store) Names() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(s.Config, "projects"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, entry := range entries {
		if name, ok := strings.CutSuffix(entry.Name(), ".toml"); ok && !strings.HasPrefix(name, ".") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, err
}

// Load reads and resolves one project.
func (s Store) Load(name string) (Project, error) {
	if err := checkName("project", name); err != nil {
		return Project{}, err
	}
	data, err := os.ReadFile(s.File(name))
	if errors.Is(err, fs.ErrNotExist) {
		return Project{}, fmt.Errorf("no project %q", name)
	}
	if err != nil {
		return Project{}, err
	}
	return s.resolve(name, data)
}

// All loads every project. One broken file fails the whole call, so that a
// sync never treats its links as unwanted.
func (s Store) All() ([]Project, error) {
	names, err := s.Names()
	if err != nil {
		return nil, err
	}
	projects := make([]Project, 0, len(names))
	for _, name := range names {
		p, err := s.Load(name)
		if err != nil {
			return nil, err
		}
		projects = append(projects, p)
	}
	return projects, nil
}

func (s Store) resolve(name string, data []byte) (Project, error) {
	var f file
	path := s.File(name)
	if err := parse(path, data, &f); err != nil {
		return Project{}, err
	}
	p := Project{Name: name, Description: f.Description, Dir: filepath.Join(s.Views, name), Repos: []Repo{}, Entries: f.Repos}
	taken := map[string]string{}
	for _, entry := range f.Repos {
		pattern := s.Expand(entry.Path)
		if !filepath.IsAbs(pattern) {
			return Project{}, fmt.Errorf("%s: path %q must be absolute or start with ~", path, entry.Path)
		}
		wildcard := IsPattern(entry.Path)
		if wildcard && entry.Name != "" {
			return Project{}, fmt.Errorf("%s: wildcard %q cannot have a name", path, entry.Path)
		}
		if !wildcard && entry.Exclude != nil {
			return Project{}, fmt.Errorf("%s: exclude requires a wildcard path, got %q", path, entry.Path)
		}
		matches, err := match(pattern, wildcard)
		if err != nil {
			return Project{}, fmt.Errorf("%s: %q: %w", path, entry.Path, err)
		}
		if len(matches) == 0 {
			p.Warnings = append(p.Warnings, "nothing matches "+entry.Path)
		}
		for _, dir := range matches {
			if slices.Contains(entry.Exclude, filepath.Base(dir)) {
				continue
			}
			repo := Repo{Name: entry.Name, Path: dir, Description: entry.Description, Instructions: instructions(dir)}
			if repo.Name == "" {
				repo.Name = filepath.Base(dir)
			}
			if other, ok := taken[repo.Name]; ok {
				if other == dir {
					continue // named twice, or also matched by a wildcard
				}
				return Project{}, fmt.Errorf("project %s: %s and %s are both called %q; give one a name", name, other, dir, repo.Name)
			}
			if repo.Name == "AGENTS.md" || repo.Name != filepath.Base(repo.Name) {
				return Project{}, fmt.Errorf("project %s: %q cannot be used as a repo name", name, repo.Name)
			}
			taken[repo.Name] = dir
			p.Repos = append(p.Repos, repo)
		}
	}
	return p, nil
}

// IsPattern reports whether a path is a wildcard.
func IsPattern(path string) bool { return strings.ContainsAny(path, "*?[") }

// match takes a named directory as is; wildcards skip hidden and non-git ones.
func match(pattern string, wildcard bool) ([]string, error) {
	if !wildcard {
		if info, err := os.Stat(pattern); err != nil || !info.IsDir() {
			return nil, nil
		}
		return []string{pattern}, nil
	}
	matches, err := filepath.Glob(pattern)
	return slices.DeleteFunc(matches, func(dir string) bool {
		_, err := os.Stat(filepath.Join(dir, ".git"))
		return err != nil || strings.HasPrefix(filepath.Base(dir), ".")
	}), err
}

func instructions(dir string) string {
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}
