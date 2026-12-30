package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// shellInit wraps proj in a function, since only the shell can change its own
// directory. -h and --help go to the binary so their text is not used as a path.
var shellInit = map[string]string{
	"bash": posixInit,
	"zsh":  posixInit,
	"fish": `function proj
    if test "$argv[1]" = cd; and not contains -- -h $argv; and not contains -- --help $argv
        set -l dir (command proj path $argv[2..])
        or return
        cd $dir
    else
        command proj $argv
    end
end
`,
}

const posixInit = `proj() {
  if [[ ${1-} == cd && " $* " != *" -h "* && " $* " != *" --help "* ]]; then
    local dir
    dir="$(command proj path "${@:2}")" && builtin cd -- "$dir"
  else
    command proj "$@"
  fi
}
`

func (a *app) cdCommands() []*cobra.Command {
	path := &cobra.Command{
		Use:   "path [PROJECT [REPO]]",
		Short: "Print the directory of a project or one of its repos",
		Long: "Print the folder of PROJECT, or the checkout of REPO in it. With neither,\n" +
			"print the folder of the project holding the current directory, or the parent\n" +
			"of all project folders when there is none.",
		Args:              cobra.MaximumNArgs(2),
		ValidArgsFunction: a.completeRepo,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.path(cmd.OutOrStdout(), args)
		},
	}
	// The shell function handles cd; this is here for help and completion, and
	// to say what is missing when the function is not loaded.
	cd := &cobra.Command{
		Use:   "cd [PROJECT [REPO]]",
		Short: "Go to a project or one of its repos (needs proj init)",
		Long: "Go to the directory that `proj path` prints. This needs the shell function:\n\n" +
			"  eval \"$(proj init zsh)\"    # or bash\n" +
			"  proj init fish | source",
		Args:              cobra.MaximumNArgs(2),
		ValidArgsFunction: a.completeRepo,
		RunE: func(*cobra.Command, []string) error {
			return errors.New(`cd needs the shell function: add eval "$(proj init zsh)" to your shell config (see proj cd --help)`)
		},
	}
	initCmd := &cobra.Command{
		Use:       "init zsh|bash|fish",
		Short:     "Print the shell function behind proj cd",
		Args:      cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		ValidArgs: []string{"zsh", "bash", "fish"},
		// Shell startup must not fail on a broken project file or config.
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := io.WriteString(cmd.OutOrStdout(), shellInit[args[0]])
			return err
		},
	}
	return []*cobra.Command{path, cd, initCmd}
}

func (a *app) path(out io.Writer, args []string) error {
	dir, err := a.directory(args)
	if err != nil {
		return err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("%s is not a directory; run proj sync", dir)
	}
	_, err = fmt.Fprintln(out, dir)
	return err
}

func (a *app) directory(args []string) (string, error) {
	if len(args) == 0 {
		found, err := a.containing(".")
		if err != nil {
			return "", err
		}
		switch len(found) {
		case 0:
			return a.store.Views, nil
		case 1:
			return found[0].Dir, nil
		}
		names := make([]string, len(found))
		for i, p := range found {
			names[i] = p.Name
		}
		return "", fmt.Errorf("in several projects, name one: %s", strings.Join(names, ", "))
	}
	p, err := a.store.Load(args[0])
	if err != nil {
		return "", err
	}
	if len(args) == 1 {
		return p.Dir, nil
	}
	for _, repo := range p.Repos {
		if repo.Name == args[1] {
			return repo.Path, nil
		}
	}
	return "", fmt.Errorf("no repo %q in project %s", args[1], p.Name)
}

func (a *app) completeRepo(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 1 {
		return a.completeRemove(cmd, args, prefix)
	}
	return a.completeProject(cmd, args, prefix)
}
