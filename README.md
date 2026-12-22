# rex-workspaces

Git worktrees for [Rex](https://www.superlogical.com/rex), the terminal by Superlogical: a session per repository, a tab per worktree.

Press a key, type a name, and you are in a fresh worktree with Claude Code and a shell ready. Start another while the first is still going; they don't touch each other's files. When you are done, close the tab, and the worktree is cleaned up for you.

![⌘N opens a repository as a session; ⌃⌘N starts a worktree in a tab of its own, with Claude Code ready in it](docs/demo.gif)

## Why

Worktrees let you, or several coding agents, work on one repository at the same time. Looking after them by hand is the tedious part: thinking up a path and a branch, setting up the panes, and later working out which ones are safe to delete.

| By hand | With rex-workspaces |
|---|---|
| Think up a path and a branch, `git worktree add`, then `cd` | ⌃⌘N, then type what the tab is for |
| Split the panes and start your tools each time | Each tab opens in your layout |
| Look for the tab that had that repository | ⌘N lists your repositories; pick one to see its worktrees and what the agent in each is doing |
| `git worktree remove`, once you are sure nothing is lost | Close the tab: it is removed if its work is safe in Git, and kept if not |

## Quick start

You need [Rex](https://www.superlogical.com/rex) and Git on macOS ([details](#requirements)).

### 1. Install

```sh
brew install babarot/tap/rex-workspaces
```

<details>
<summary>Nix, or a release archive</summary>

- [Nix](https://nixos.org/): `nix profile install github:babarot/rex-workspaces`, or the flake as an input: `inputs.rex-workspaces.url = "github:babarot/rex-workspaces";`. The plugin is in `share/rex-workspaces/lua/` of the package.
- A [release](https://github.com/babarot/rex-workspaces/releases): the archive for your OS and CPU has the CLI, `lua/` and `skills/`. Put the CLI on your PATH and `lua/` where you like. You can [verify where it was built](docs/reference.md#verifying-a-release).

</details>

### 2. Add it to `~/.config/rex/init.lua`

```lua
-- Homebrew on Apple silicon. Elsewhere, the lua/ directory of your install
local lua = "/opt/homebrew/share/rex-workspaces/lua/"
package.path = lua .. "?.lua;" .. lua .. "?/init.lua;" .. package.path

local workspaces = require("rex-workspaces")
workspaces.setup{
  -- Lists the repositories to pick from: here, those under ~/src.
  -- With ghq: repos = "ghq list --full-path"
  repos = [[find ~/src -maxdepth 4 -name .git -prune | sed 's|/\.git$||']],
}

rex.bind("cmd+n", "workspaces_open_repo")
rex.bind("ctrl+cmd+n", "workspaces_open")
```

### 3. Try it

Reload the config with `rex config reload`, then:

1. ⌘N: pick a repository. It opens as a session, with a shell in its main checkout.
2. ⌃⌘N: type a name for what you are about to do. A tab of that name opens in a new worktree. Its branch gets a made-up name, such as `brave-harbor-0d49`.
3. Work, commit, and push or merge. Then close the tab.

Worktrees go in `~/.rex/worktrees`, outside your repository, so nothing is added to your checkout.

## Closing a tab is safe

When you close a worktree's tab, the worktree is removed only if all of this holds:

- rex-workspaces made it
- nothing is uncommitted
- every commit is on another branch or a remote
- nothing is still running in it, and it isn't locked

Otherwise it stays, and a notification tells you why. You can open it again from ⌘N.

Two things to know. Files Git ignores, such as `.env` and `node_modules`, don't count as work and go with the worktree. And after a squash merge, once the remote branch is gone, the worktree is kept, since its original commits are on no other branch. [Cleaning up](docs/cleanup.md) has the exact rules and the other limits.

## Make it yours

A tab opens with Claude Code beside a shell. To change that, give `setup` a `layout`. This one puts Claude Code beside Neovim:

```lua
workspaces.setup{
  -- ...
  layout = function(wt)
    return rex.layout.horizontal(0.5,
      workspaces.pane(wt, "claude", { label = "agent" }),
      workspaces.pane(wt, "nvim"))
  end,
}
```

Any command works in a pane, so the agent can be another one, or none at all. Other options choose where worktrees go, what new branches start from, and more: see [Options](docs/reference.md#options).

## Let agents hand off work

With the skill that comes with rex-workspaces, you can tell your coding agent "ask the api repository to add this endpoint". It opens a worktree tab in that repository and starts an agent there with the request, while yours carries on.

For Claude Code, link the skill where it looks for them:

```sh
mkdir -p ~/.claude/skills
ln -s "$(brew --prefix)/share/rex-workspaces/skills/rex-workspaces" ~/.claude/skills/
```

A layout of your own has to pass the request on to its agent: see [The skill for agents](docs/reference.md#the-skill-for-agents). Scripts can open worktrees as well, with `rex do workspaces_open`: see [Scripting](docs/reference.md#scripting).

## Learn more

- [Reference](docs/reference.md): options, actions, layouts, scripting, sessions on another host
- [Cleaning up](docs/cleanup.md): when a worktree is removed or kept, and what the checks can't see
- [Changelog](CHANGELOG.md)

## Requirements

- Rex 1.0.1 or later, with the CLI and `rex` on PATH on the session's machine
- Git
- `lsof` and `ps`
- Perl, for when you last talked with an agent in a worktree (optional)
- macOS; Linux is untested

## Development

`mise tasks` lists the tasks: `mise run test`, `mise run test:lua`, `mise run lint` and `mise run vuln` are what CI runs.

The watcher's tests read what Rex printed, kept in `internal/watch/testdata/rex`. CI has no Rex, so before a release and after updating Rex, run `mise run test:rex` against yours: it says whether Rex still answers the same. If it doesn't, `mise run test:rex:capture` captures it again, in a session of its own; read the diff, then run the tests.

`MIN_REX` is the oldest Rex server supported. Code that only an older server needs is marked `compat(rex<X.Y.Z)`, with the first version that doesn't need it; `mise run compat` lists the marks. To stop supporting a version, raise `MIN_REX` and the version under Requirements: `mise run lint` then fails until the code marked for it is gone. At run time, look for the feature itself (`if rex.exec.session`), not the version, so that previews work too.
