package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/sfrieds3/proj/internal/project"
)

type projectStatus struct {
	Name     string       `json:"name"`
	Repos    []repoStatus `json:"repos"`
	Warnings []string     `json:"warnings,omitempty"`
}

// repoStatus is the local git state of a repo. Fields git could not answer are
// left out: ahead and behind need an upstream.
type repoStatus struct {
	Name      string      `json:"name"`
	Path      string      `json:"path"`
	Branch    string      `json:"branch,omitempty"`
	Dirty     *int        `json:"dirty,omitempty"`
	Ahead     *int        `json:"ahead,omitempty"`
	Behind    *int        `json:"behind,omitempty"`
	Worktrees int         `json:"worktrees,omitempty"`
	Error     string      `json:"error,omitempty"`
	Sync      *syncStatus `json:"sync,omitempty"`
}

func (a *app) statusCommand() *cobra.Command {
	var sync bool
	cmd := &cobra.Command{
		Use:   "status [PROJECT]",
		Short: "Show the git state of a project's repos (default: the projects here)",
		Long: "Show each repo's branch, dirty files, commits ahead of and behind its\n" +
			"upstream as of the last fetch, and worktrees. Without PROJECT, covers the\n" +
			"projects holding the current directory and exits 1 if there are none.\n" +
			"--sync also asks the repos CLI about each repo it manages.",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: a.completeProject,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.status(cmd.OutOrStdout(), args, sync)
		},
	}
	cmd.Flags().BoolVar(&sync, "sync", false, "add sync state from the repos CLI")
	cmd.Flags().BoolVar(&a.json, "json", false, "print JSON")
	return cmd
}

// addSync asks about every project's repos at once.
func addSync(manager *repos, statuses []projectStatus) {
	var paths []string
	for _, s := range statuses {
		for _, r := range s.Repos {
			paths = append(paths, r.Path)
		}
	}
	found := manager.status(paths)
	for _, s := range statuses {
		for i := range s.Repos {
			s.Repos[i].Sync, found = found[0], found[1:]
		}
	}
}

func (a *app) status(out io.Writer, args []string, sync bool) error {
	var projects []project.Project
	if len(args) > 0 {
		p, err := a.store.Load(args[0])
		if err != nil {
			return err
		}
		projects = []project.Project{p}
	} else {
		var err error
		if projects, err = a.containing("."); err != nil {
			return err
		}
	}
	// Fail before the slow part if repos cannot be used.
	var manager *repos
	if sync && len(projects) > 0 {
		var err error
		if manager, err = openRepos(); err != nil {
			return err
		}
	}
	statuses := []projectStatus{}
	for _, p := range projects {
		s := projectStatus{Name: p.Name, Repos: []repoStatus{}, Warnings: p.Warnings}
		for _, repo := range p.Repos {
			s.Repos = append(s.Repos, gitStatus(repo))
		}
		statuses = append(statuses, s)
	}
	if manager != nil {
		addSync(manager, statuses)
	}
	if a.json {
		if err := emit(out, statuses); err != nil {
			return err
		}
	} else if err := printStatus(out, statuses); err != nil {
		return err
	}
	if len(projects) == 0 {
		return errNone
	}
	return nil
}

// readGit runs git without letting it write: status would otherwise refresh the
// index, and a configured fsmonitor would start a daemon.
func readGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-C", dir}, args...)...)
	// These would point git at another repo, as when run from a git hook.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return name == "GIT_DIR" || name == "GIT_WORK_TREE" || name == "GIT_INDEX_FILE" || name == "GIT_COMMON_DIR"
	})
	out, err := cmd.Output()
	if err != nil {
		return "", gitError(err)
	}
	return string(out), nil
}

func gitStatus(repo project.Repo) repoStatus {
	r := repoStatus{Name: repo.Name, Path: repo.Path}
	out, err := readGit(repo.Path, "status", "--porcelain=v2", "--branch", "--untracked-files=all", "-z")
	if err != nil {
		r.Error = err.Error()
		return r
	}
	dirty := 0
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		field := fields[i]
		switch {
		case field == "":
		case strings.HasPrefix(field, "# branch.head "):
			r.Branch = strings.TrimPrefix(field, "# branch.head ")
		case strings.HasPrefix(field, "# branch.ab "):
			var ahead, behind int
			if _, err := fmt.Sscanf(field, "# branch.ab +%d -%d", &ahead, &behind); err == nil {
				r.Ahead, r.Behind = &ahead, &behind
			}
		case strings.HasPrefix(field, "#"):
		default:
			dirty++
			if strings.HasPrefix(field, "2 ") {
				i++ // a rename is followed by its old path
			}
		}
	}
	r.Dirty = &dirty
	out, err = readGit(repo.Path, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		r.Error = err.Error()
		return r
	}
	// An empty field ends each record; skip bare repos and deleted worktrees.
	for record := range strings.SplitSeq(out, "\x00\x00") {
		usable := strings.HasPrefix(record, "worktree ")
		for field := range strings.SplitSeq(record, "\x00") {
			if field == "bare" || field == "prunable" || strings.HasPrefix(field, "prunable ") {
				usable = false
			}
		}
		if usable {
			r.Worktrees++
		}
	}
	return r
}

func printStatus(out io.Writer, statuses []projectStatus) error {
	for _, s := range statuses {
		if len(statuses) > 1 {
			fmt.Fprintf(out, "%s:\n", s.Name)
		}
		table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		for _, r := range s.Repos {
			columns := []string{r.Name}
			if r.Error != "" {
				// One cell, so a long message does not widen the columns.
				message := "error: " + r.Error
				if r.Sync != nil {
					message += "; " + r.Sync.String()
				}
				columns = append(columns, message)
			} else {
				dirty, upstream := "clean", "no upstream"
				if *r.Dirty > 0 {
					dirty = fmt.Sprintf("%d dirty", *r.Dirty)
				}
				if r.Ahead != nil {
					upstream = fmt.Sprintf("ahead %d behind %d", *r.Ahead, *r.Behind)
				}
				worktrees := fmt.Sprintf("%d worktrees", r.Worktrees)
				if r.Worktrees == 1 {
					worktrees = "1 worktree"
				}
				columns = append(columns, r.Branch, dirty, upstream, worktrees)
				if r.Sync != nil {
					columns = append(columns, r.Sync.String())
				}
			}
			fmt.Fprintln(table, strings.Join(columns, "\t"))
		}
		if err := table.Flush(); err != nil {
			return err
		}
		for _, warning := range s.Warnings {
			fmt.Fprintf(out, "warning: %s\n", warning)
		}
	}
	return nil
}

// gitError keeps git's own first line, which says more than an exit status.
func gitError(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if line := firstLine(exit.Stderr); line != "" {
			return errors.New(strings.TrimPrefix(line, "fatal: "))
		}
	}
	return err
}

func firstLine(data []byte) string {
	line, _, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
	return line
}
