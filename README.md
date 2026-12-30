# proj

<p align="center"><img src=".github/proj-avatar.svg" width="144" height="144" alt="proj: a project folder holding three repos"></p>

<p align="center">
  <a href="https://github.com/sfrieds3/proj/actions/workflows/ci.yml"><img src="https://github.com/sfrieds3/proj/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/sfrieds3/proj/releases"><img src="https://img.shields.io/github/v/release/sfrieds3/proj" alt="Latest release"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/sfrieds3/proj" alt="Go version">
  <a href="LICENSE"><img src="https://img.shields.io/github/license/sfrieds3/proj" alt="License"></a>
</p>

Group related repos into projects that you and your coding agents can look up.

## Install

```sh
go install github.com/sfrieds3/proj/cmd/proj@latest
```

Then `proj skill` installs the [agent skill](#agent-skill). From a clone, `just link` installs the binary and links the skill instead.

## Use

```sh
proj add demo                       # add the repo you are in
proj add demo ~/code/demo-lib -d "shared library"
proj add demo '~/code/demo-group/*' # quoted: stays a wildcard
proj which                          # which projects is this repo in?
proj show demo
proj status                         # git state of the repos around you
proj status demo --sync
proj list
proj remove demo demo-lib           # by name or path
proj remove demo                    # the whole project
```

`show`, `list`, `which` and `status` take `--json`. `which` works from inside any repo in a project, a git worktree of one, or the project folder, and exits 1 when nothing matches.

### Go to a project

Add the shell function to your shell config:

```sh
eval "$(proj init zsh)"    # ~/.zshrc; or bash in ~/.bashrc
proj init fish | source    # ~/.config/fish/config.fish
```

```sh
proj cd demo            # the project folder
proj cd demo demo-lib   # that repo's own checkout
proj cd                 # from inside a repo, up to its project folder
```

With no project here, plain `proj cd` goes to `~/projects`; in several, it lists them and stays put. `proj path` takes the same arguments and only prints the directory, for scripts: `ls "$(proj path demo)"`.

### Status

`proj status [PROJECT]` prints one line per repo: branch, dirty files (untracked ones included), commits ahead of and behind its upstream, and worktrees (the main checkout included). Without `PROJECT` it covers the projects holding the current directory, like `which`. It never writes to a repo or fetches, so ahead and behind are as of the last fetch.

`--sync` needs a [`repos`](https://github.com/sfrieds3/repos) with `--json` support on `PATH`, and fails with a message if there is none. For each project repo that `repos` manages at the same local path it adds `in sync`, `pending` or `blocked` with a short reason, and `not managed` for the rest. `repos` checks the live remote and its SSH checkouts, so this is slower.

With `--json` the output is a list of projects, each with `name`, `repos` and any `warnings`. A repo has `name`, `path`, `branch`, `dirty` (a count), `ahead`, `behind` (both left out without an upstream), `worktrees`, `error` when git cannot read it, and with `--sync` a `sync` object with `state` (`in_sync`, `pending`, `blocked`, `not_managed`) and `reason`.

Shell completion: `proj completion zsh|bash|fish`.

## Agent skill

`proj skill` installs the agent skill bundled in the binary, so no checkout is needed. It writes to `~/.agents/skills` by default; `--claude`, `--pi` or `--all` choose other places, and `--local` uses the current git repo instead of home. After upgrading, run it with `--overwrite` to replace the old copy.

```sh
proj skill --agents --claude
```

## Telling agents about a project

`proj context` prints the other repos in your project and which instruction files to read for each, so an agent working in one repo knows about the rest. It prints nothing outside a project.

```sh
proj context                 # Pi's files: AGENTS.md or CLAUDE.md, plus .pi/AGENTS*.md
proj context --agent claude  # CLAUDE.md and .claude/rules, else AGENTS.md
proj context --agent codex   # AGENTS.override.md, else AGENTS.md
```

`proj hook` runs it for you at the start of every session. It adds a `SessionStart` hook to `~/.claude/settings.json` and `~/.codex/hooks.json` (plus `SubagentStart` for Claude, whose subagents do not see the first), and writes a Pi extension to `~/.pi/agent/extensions/proj.ts`. `--claude`, `--codex` or `--pi` sets up only those, and running it again is safe. `CLAUDE_CONFIG_DIR`, `CODEX_HOME` and `PI_CODING_AGENT_DIR` are honored. Codex asks you to trust a new hook the next time it starts.

To uninstall, delete the `proj context` entries from the two JSON files and remove `proj.ts`.

## Project folders

Each project gets a folder in `~/projects` holding symlinks to its repos, plus an `AGENTS.md` listing them by relative path, so an agent can be started there. Include the repo folder in the path when searching: search tools do not follow symlinks they find on their own.

`add` and `remove` keep the folders current. Only the marked block of `AGENTS.md` is rewritten, so your notes around it stay, and `proj` only removes links it recorded in `~/projects/.proj-links.json`.

## Files

One file per project, `~/.config/proj/projects/<name>.toml` (`$XDG_CONFIG_HOME` is honored):

```toml
description = "What this project is"

[[repos]]
path = "~/code/demo-app"        # absolute or starting with ~
name = "app"                    # optional; defaults to the folder name
description = "the web app"     # optional

[[repos]]
path = "~/code/demo-group/*"    # git checkouts only; hidden folders skipped
exclude = ["demo-old", "demo-fork"]
```

On a wildcard entry, `exclude` skips exact folder names. It applies only to that entry, so you can list an excluded repo separately with its own name or description.

Run `proj sync` after editing by hand. `add` and `remove` leave your comments in place.

To keep project folders somewhere else, set `dir = "~/work"` in `~/.config/proj/config.toml`. Changing it does not clean up the old folder.

## Develop

`mise install` installs the pinned Go version. `just check` runs what CI runs, and `just hooks` enables the local commit message check.
