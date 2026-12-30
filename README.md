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
proj list
proj remove demo demo-lib           # by name or path
proj remove demo                    # the whole project
```

`show`, `list` and `which` take `--json`. `which` works from inside any repo in a project, a git worktree of one, or the project folder, and exits 1 when nothing matches.

Shell completion: `proj completion zsh|bash|fish`.

## Agent skill

`proj skill` installs the agent skill bundled in the binary, so no checkout is needed. It writes to `~/.agents/skills` by default; `--claude`, `--pi` or `--all` choose other places, and `--local` uses the current git repo instead of home. After upgrading, run it with `--overwrite` to replace the old copy.

```sh
proj skill --agents --claude
```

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
