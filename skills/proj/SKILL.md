---
name: proj
description: Look up which project the current repo belongs to and where its related repos live, with the proj CLI. Use when a task may span repos ("the API side", "the other service", "update the client too"), when asked what a project contains, or when asked to add or remove a repo from a project.
---

# proj: related repos

`proj which --json` lists the projects holding the current directory. Each has a `description` and `repos` with `name`, `path`, `description`, `instructions`, and `current` for the one you are in. It exits 1 with `[]` when the directory is in no project; carry on without one.

- Search and edit a related repo at its `path`, not through the project folder's symlinks.
- Read its `instructions` file before working in it.
- `proj list --json` and `proj show NAME --json` cover projects you are not in.

`proj path NAME [REPO]` prints a project folder or a repo's checkout. `proj cd` is a shell function for the user; use `proj path` instead.

`proj status [PROJECT] --json` gives each repo's `branch`, `dirty` file count, `ahead`/`behind` its upstream as of the last fetch, and `worktrees`, without writing or fetching. Add `--sync` only when asked whether checkouts are in sync: it runs the `repos` CLI, which contacts remotes, and each repo gets `sync.state` (`in_sync`, `pending`, `blocked`, `not_managed`) and `sync.reason`.

Change projects only when the user asks: `proj add NAME PATH -d "what it is for"`, `proj remove NAME REPO`. `proj remove NAME` with no repo deletes the whole project.

To skip repos in a wildcard entry such as `path = "~/code/demo-group/*"`, set `exclude = ["demo-old", "demo-fork"]` in that `[[repos]]` table and run `proj sync`. Names match folders exactly and affect only that entry.

`proj context` prints the same list as a short note for an agent. `proj hook` (`--claude`, `--codex`, `--pi`) makes new sessions run it automatically; run it only when the user asks.

`proj skill` installs or updates this skill (`--claude`, `--pi`, `--all`; `--overwrite` after upgrading proj). Run it only when the user asks.
