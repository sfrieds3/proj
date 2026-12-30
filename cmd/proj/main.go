// Command proj groups related repos into projects that people and coding
// agents can look up.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sfrieds3/proj/internal/hook"
	"github.com/sfrieds3/proj/internal/project"
	"github.com/sfrieds3/proj/internal/skill"
	"github.com/sfrieds3/proj/internal/view"
	"github.com/sfrieds3/proj/skills"
)

var version = ""

// errNone makes `proj which` exit 1 without a message.
var errNone = errors.New("no project")

func main() {
	cmd := root()
	if err := cmd.Execute(); err != nil {
		if !errors.Is(err, errNone) {
			fmt.Fprintln(os.Stderr, "proj:", err)
			os.Exit(2)
		}
		os.Exit(1)
	}
}

type app struct {
	store project.Store
	json  bool
}

func root() *cobra.Command {
	a := &app{}
	if version == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			version = info.Main.Version
		}
	}
	cmd := &cobra.Command{
		Use:           "proj",
		Short:         "Group related repos into projects",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(*cobra.Command, []string) (err error) {
			a.store, err = project.Open()
			return err
		},
	}

	var name, description string
	add := &cobra.Command{
		Use:   "add PROJECT [PATH...]",
		Short: "Add repos to a project (default: the current repo)",
		Long: "Add repos to a project, creating it if needed, then rebuild its folder.\n" +
			"With no PATH, adds the current git repo. Quote a wildcard to keep it a wildcard.",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: a.completeAdd,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.add(cmd.OutOrStdout(), args[0], args[1:], name, description)
		},
	}
	add.Flags().StringVarP(&name, "name", "n", "", "call the repo this in the project (one PATH)")
	add.Flags().StringVarP(&description, "description", "d", "", "what the repo is for (one PATH)")

	remove := &cobra.Command{
		Use:               "remove PROJECT [PATH|NAME]",
		Aliases:           []string{"rm"},
		Short:             "Remove a repo from a project, or the whole project",
		Args:              cobra.RangeArgs(1, 2),
		ValidArgsFunction: a.completeRemove,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.remove(cmd.OutOrStdout(), args)
		},
	}
	list := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List projects",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.list(cmd.OutOrStdout())
		},
	}
	show := &cobra.Command{
		Use:               "show PROJECT",
		Short:             "Show a project's repos",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeProject,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.store.Load(args[0])
			if err != nil {
				return err
			}
			if a.json {
				return emit(cmd.OutOrStdout(), p)
			}
			printProject(cmd.OutOrStdout(), p)
			return nil
		},
	}
	which := &cobra.Command{
		Use:   "which [PATH]",
		Short: "Show the projects that contain a path (default: here)",
		Long: "Show the projects that contain a path, from inside any of their repos,\n" +
			"a git worktree of one, or the project folder. Exits 1 if there are none.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}
			return a.which(cmd.OutOrStdout(), path)
		},
	}
	var agent, event string
	contextCmd := &cobra.Command{
		Use:   "context [PATH]",
		Short: "Tell an agent about the other repos in this project",
		Long: "Print the other repos in the projects holding a path (default: here) and\n" +
			"which of their instruction files the agent should read. Prints nothing\n" +
			"outside a project.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}
			if event == "" {
				return a.context(cmd.OutOrStdout(), path, agent)
			}
			var text bytes.Buffer
			if err := a.context(&text, path, agent); err != nil || text.Len() == 0 {
				return err
			}
			// Some events only take their context as JSON.
			return emit(cmd.OutOrStdout(), map[string]any{"hookSpecificOutput": map[string]string{
				"hookEventName": event, "additionalContext": text.String(),
			}})
		},
	}
	contextCmd.Flags().StringVar(&agent, "agent", "pi", "claude, codex or pi")
	contextCmd.Flags().StringVar(&event, "event", "", "wrap the output as JSON for this hook event")
	_ = contextCmd.RegisterFlagCompletionFunc("agent", cobra.FixedCompletions([]string{"claude", "codex", "pi"}, cobra.ShellCompDirectiveNoFileComp))

	var hooks hook.Options
	hookCmd := &cobra.Command{
		Use:   "hook",
		Short: "Run proj context when agent sessions start",
		Long: "Add a SessionStart hook to Claude Code and Codex, and an extension to Pi,\n" +
			"so new sessions learn about the project's repos. Sets up all three unless\n" +
			"you name some. Safe to run again.",
		Args: cobra.NoArgs,
		// Installing needs no project files, so a broken one must not stop it.
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
		RunE: func(cmd *cobra.Command, _ []string) error {
			return hook.Install(cmd.OutOrStdout(), hooks)
		},
	}
	hookCmd.Flags().BoolVar(&hooks.Claude, "claude", false, "Claude Code only")
	hookCmd.Flags().BoolVar(&hooks.Codex, "codex", false, "Codex only")
	hookCmd.Flags().BoolVar(&hooks.Pi, "pi", false, "Pi only")

	sync := &cobra.Command{
		Use:   "sync",
		Short: "Rebuild the project folders after editing files by hand",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			projects, err := a.store.All()
			if err != nil {
				return err
			}
			return a.apply(cmd.OutOrStdout(), projects)
		},
	}
	var opts skill.Options
	skillCmd := &cobra.Command{
		Use:   "skill",
		Short: "Install the bundled agent skill",
		Args:  cobra.NoArgs,
		// Installing needs no project files, so a broken one must not stop it.
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
		RunE: func(cmd *cobra.Command, _ []string) error {
			return skill.Install(cmd.OutOrStdout(), "proj", skills.Skill, opts)
		},
	}
	flags := skillCmd.Flags()
	flags.BoolVar(&opts.Agents, "agents", false, "install in .agents/skills (default)")
	flags.BoolVar(&opts.Claude, "claude", false, "install in .claude/skills")
	flags.BoolVar(&opts.Pi, "pi", false, "install in Pi's skills folder")
	flags.BoolVar(&opts.All, "all", false, "install in all three")
	flags.BoolVar(&opts.Local, "local", false, "install in the current git repo, not home")
	flags.BoolVar(&opts.Overwrite, "overwrite", false, "replace a skill that differs")
	for _, c := range []*cobra.Command{list, show, which} {
		c.Flags().BoolVar(&a.json, "json", false, "print JSON")
	}
	cmd.AddCommand(add, remove, list, show, which, a.statusCommand(), sync, contextCmd, hookCmd, skillCmd)
	cmd.AddCommand(a.cdCommands()...)
	return cmd
}

// absolute makes a command-line path absolute, leaving ~ for the store.
func (a *app) absolute(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		return a.store.Expand(path), nil
	}
	return filepath.Abs(path)
}

func git(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSuffix(string(out), "\n"), err
}

// mainCheckout is the main working tree of the repo holding dir, or "".
func mainCheckout(dir string) string {
	common, err := git(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || filepath.Base(common) != ".git" {
		return ""
	}
	return filepath.Dir(common)
}

func (a *app) add(out io.Writer, name string, paths []string, repoName, description string) error {
	if len(paths) == 0 {
		top := mainCheckout(".")
		if top == "" {
			return errors.New("not in a git repository; name a path to add")
		}
		paths = []string{top}
	}
	if (repoName != "" || description != "") && len(paths) != 1 {
		return errors.New("--name and --description need exactly one path")
	}
	var entries []project.Entry
	for _, path := range paths {
		full, err := a.absolute(path)
		if err != nil {
			return err
		}
		if !project.IsPattern(path) {
			if info, err := os.Stat(full); err != nil || !info.IsDir() {
				return fmt.Errorf("%s is not a directory", path)
			}
		}
		entries = append(entries, project.Entry{Path: full, Name: repoName, Description: description})
	}
	change, err := a.store.Add(name, entries)
	if err != nil {
		return err
	}
	return a.commit(out, change)
}

// commit writes a project file only if every folder can still be built.
func (a *app) commit(out io.Writer, change project.Change) error {
	names, err := a.store.Names()
	if err != nil {
		return err
	}
	projects := []project.Project{change.Project}
	for _, name := range names {
		if name == change.Project.Name {
			continue
		}
		p, err := a.store.Load(name)
		if err != nil {
			return err
		}
		projects = append(projects, p)
	}
	plan, err := view.New(a.store.Views, projects)
	if err != nil {
		return err
	}
	if err := change.Write(); err != nil {
		return err
	}
	if err := plan.Apply(); err != nil {
		return err
	}
	printProject(out, change.Project)
	return nil
}

func (a *app) remove(out io.Writer, args []string) error {
	name := args[0]
	if len(args) == 2 {
		full, err := a.absolute(args[1])
		if err != nil {
			return err
		}
		change, err := a.store.Remove(name, args[1], full)
		if err != nil {
			return err
		}
		return a.commit(out, change)
	}
	if err := a.store.Delete(name); err != nil {
		return err
	}
	fmt.Fprintf(out, "removed project %s\n", name)
	projects, err := a.store.All()
	if err != nil {
		return err
	}
	return a.apply(io.Discard, projects)
}

func (a *app) apply(out io.Writer, projects []project.Project) error {
	plan, err := view.New(a.store.Views, projects)
	if err != nil {
		return err
	}
	if err := plan.Apply(); err != nil {
		return err
	}
	for _, p := range projects {
		printProject(out, p)
	}
	return nil
}

func (a *app) list(out io.Writer) error {
	projects, err := a.store.All()
	if err != nil {
		return err
	}
	if a.json {
		return emit(out, projects)
	}
	for _, p := range projects {
		line := fmt.Sprintf("%s (%d)", p.Name, len(p.Repos))
		if p.Description != "" {
			line += "  " + p.Description
		}
		fmt.Fprintln(out, line)
	}
	return nil
}

// resolved follows symlinks, so paths compare equal however they were reached.
func resolved(path string) string {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}
	return path
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

// containing lists the projects holding path, marking the repos that do.
func (a *app) containing(path string) ([]project.Project, error) {
	full, err := a.absolute(path)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(full); err != nil {
		return nil, err
	}
	full = resolved(full)
	candidates := []string{full}
	if top := mainCheckout(full); top != "" {
		candidates = append(candidates, resolved(top))
	}
	projects, err := a.store.All()
	if err != nil {
		return nil, err
	}
	found := []project.Project{}
	for _, p := range projects {
		match := within(full, resolved(p.Dir))
		for i, repo := range p.Repos {
			dir := resolved(repo.Path)
			for _, candidate := range candidates {
				if within(candidate, dir) {
					p.Repos[i].Current, match = true, true
				}
			}
		}
		if match {
			found = append(found, p)
		}
	}
	return found, nil
}

func (a *app) which(out io.Writer, path string) error {
	found, err := a.containing(path)
	if err != nil {
		return err
	}
	if a.json {
		if err := emit(out, found); err != nil {
			return err
		}
	} else {
		for _, p := range found {
			printProject(out, p)
		}
	}
	if len(found) == 0 {
		return errNone
	}
	return nil
}

func emit(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}

func printProject(out io.Writer, p project.Project) {
	fmt.Fprintf(out, "%s  %s\n", p.Name, p.Dir)
	if p.Description != "" {
		fmt.Fprintf(out, "  %s\n", p.Description)
	}
	for _, repo := range p.Repos {
		mark := " "
		if repo.Current {
			mark = "*"
		}
		fmt.Fprintf(out, "%s %s  %s", mark, repo.Name, repo.Path)
		if repo.Description != "" {
			fmt.Fprintf(out, "  (%s)", repo.Description)
		}
		fmt.Fprintln(out)
	}
	for _, warning := range p.Warnings {
		fmt.Fprintf(out, "  warning: %s\n", warning)
	}
}

func (a *app) completeProject(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	store, err := project.Open()
	if err != nil {
		return nil, cobra.ShellCompDirectiveError
	}
	names, _ := store.Names()
	return names, cobra.ShellCompDirectiveNoFileComp
}

func (a *app) completeAdd(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveFilterDirs
	}
	return a.completeProject(cmd, args, prefix)
}

func (a *app) completeRemove(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
	if len(args) != 1 {
		return a.completeProject(cmd, args, prefix)
	}
	store, err := project.Open()
	if err != nil {
		return nil, cobra.ShellCompDirectiveError
	}
	p, err := store.Load(args[0])
	if err != nil {
		return nil, cobra.ShellCompDirectiveError
	}
	var names []string
	for _, repo := range p.Repos {
		names = append(names, repo.Name)
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}
