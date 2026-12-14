# Reference

Everything `setup` takes, the actions, and what they return. To get started, see the [README](../README.md); for when a worktree is removed, see [Cleaning up](cleanup.md).

- [Options](#options)
- [Actions](#actions)
- [The pickers](#the-pickers)
- [Layouts and a first prompt](#layouts-and-a-first-prompt)
- [Scripting](#scripting)
- [The skill for agents](#the-skill-for-agents)
- [Sessions on another host](#sessions-on-another-host)
- [Verifying a release](#verifying-a-release)

## Options

Given to `workspaces.setup{ ... }`. All of them are optional.

| Option | What it is |
|---|---|
| `bin` | The CLI, on the machine the session runs on. Default: `rex-workspaces` from PATH, which works on any host the CLI is installed on |
| `root` | Where worktrees go, as `<root>/<owner>/<repo>/<id>`. Default: `~/.rex/worktrees` |
| `repos` | A command that prints the repositories to pick from, a path per line: a string for your login shell, so pipes work, or a list. It runs each time the picker opens, so keep it quick (`-maxdepth` for `find`). Without it, only the focused pane's repository is offered; a path can be typed either way |
| `repo_home` | Your own repositories' directory, such as `~/src/github.com/you`. A name typed in the repository picker (`my-new-repo`) is then that directory's `my-new-repo`, and `owner/name` is `name` in the `owner` directory beside it. Without it, only a full path can be typed. A directory under its parent goes by `owner/repo` as its session's name even without an origin |
| `history` | `function(repo)` returning more directories that conversations about a repository were held in |
| `base` | What a new branch starts from, in the main checkout. Default: `HEAD` |
| `layout` | `function(wt)` returning a `rex.layout` for a worktree's tab. `wt` has `id`, `name`, `path`, `branch`, `root`, `repo`, `reopened` and `vars` (what `workspaces_open` was given as `vars`, else `{}`). `workspaces.pane(wt, command, { label = "agent" })` is a pane in the worktree; `command` is a list, or a string for `sh`, and `label`, optional, names the pane in the action's result. Default: `claude`, labeled `agent` and given `wt.vars.prompt` as its first prompt, beside a shell; when `claude` ends, its pane goes on as a shell |

## Actions

| Action | What it does |
|---|---|
| `workspaces_open_repo` | Pick a repository, then go to its session, open one of its worktrees, or make a new one by typing its name. A directory typed that is no repository gets a session too, after making it if it is not there (it asks first) |
| `workspaces_open` | Make a worktree of the focused pane's repository and open a tab for it; from a pane outside any repository, of the session's repository. With `name` and `repo`, of that repository with no prompt. With `base`, its branch starts from that instead of the `base` option. With `path`, open that worktree. `vars`, an object, goes to the layout as `wt.vars` |
| `workspaces_repos` | List the repositories the `repos` option prints, for a script or an agent: no prompt, nothing shown |
| `workspaces_finish` | Close the focused worktree's tab and remove the worktree, if nothing keeps it. Otherwise say why, and leave the tab |

## The pickers

A new worktree gets an ID made up for it (`brave-harbor-0d49`), used for its directory and its branch; the name you type only names its tab, and you can type the same name twice.

The repository picker puts the one the focused pane is in first, worktree or not, so Return alone goes there. The picker lists a repository's worktrees with what is going on in each: what the agent in it is doing, `no tab` for one without a tab (picking it opens one), and `kept: <reason>` for one kept when its tab was closed. The icon tells them apart at a glance: a branch for one with a tab, a folder for one without, a package for one kept, and a clock for one being opened.

## Layouts and a first prompt

A layout can take a first prompt for the agent from `vars`. The prompt is an argument of its own in the command's list, not part of the script `sh` runs, so it reaches the agent as it was typed, quotes and newlines included; pass `vars` with `--args`, from a file or stdin, to keep it out of the shell's quoting:

```lua
layout = function(wt)
  local prompt = wt.vars.prompt
  local run = [[claude "$@"; exec "${SHELL:-/bin/sh}" -l]]
  local agent = prompt and { "sh", "-c", run, "sh", "--", prompt } or run
  return rex.layout.horizontal(0.6, workspaces.pane(wt, agent, { label = "agent" }), workspaces.pane(wt))
end,
```

```sh
jq -n --rawfile prompt task.md '{name: "task", repo: "/path/to/repo", vars: {prompt: $prompt}}' |
  rex do workspaces_open --args - --json
```

Rex closes a pane when its program ends. The `exec` after `claude` leaves your shell in the pane instead, so you can quit the agent and start it again there; with `claude` alone as the command, quitting it closes the pane.

The default layout does this already.

## Scripting

Each action returns what it opened. `workspaces_open`, and `workspaces_open_repo` when it opens a worktree, return the worktree's `path` and `branch`, its session's name (`session`) and `session_id`, the tab's `window_id`, and its `panes`, each with `block_id` and `label`. A script finds the pane to work in by the label the layout gave it:

```sh
rex do workspaces_open name=fix-login repo=~/src/github.com/you/web --json |
  jq -r '.panes[] | select(.label == "agent") | .block_id'
```

The tab is shown in the app the action ran in. Run from `rex do`, which is no app, it is opened without changing what is on screen; with `-C`, in that app.

### Listing repositories

`workspaces_repos` returns the repositories the picker offers, in the order `repos` prints them, each with its `path`, its session's `name` (`owner/repo`, as the session is named), and whether that session is `open`, with its `session_id` when it is. Clones of one repository have the same `name` and share its session. Without `repos` it fails, as the picker's fallback, the focused pane's repository, is no list. When `repos` prints nothing, `repos` comes as `{}`: Rex can't tell an empty list from an empty object.

```json
{
  "repos": [
    { "path": "/Users/you/src/github.com/you/web", "name": "you/web", "open": true, "session_id": "session:01a2..." },
    { "path": "/Users/you/src/github.com/you/api", "name": "you/api", "open": false }
  ]
}
```

## The skill for agents

`skills/rex-workspaces/SKILL.md` is a skill for coding agents that read skills as `SKILL.md` (Claude Code among them). With it, an agent hands a piece of work to another repository when asked to ("ask the api repository to ..."): it picks the repository from `workspaces_repos`, asking you when more than one fits, writes a request the new agent can read on its own, opens a worktree tab in that repository's session with `workspaces_open`, passing the request as `vars.prompt`, and reads the new agent's pane once to see that the request got there. It reports where the tab is and does not wait for the work. It does not send anything to an agent already at work.

Install it where your agent reads skills, for Claude Code `~/.claude/skills/rex-workspaces/` (a link to the installed one keeps it at the plugin's version). It counts on two things from the layout:

- The agent's pane is labeled `agent` (`workspaces.pane(wt, command, { label = "agent" })`).
- The agent is given `wt.vars.prompt`, when there is one, as its first prompt, as in [the example above](#layouts-and-a-first-prompt).

The default layout does both. With a layout of your own that doesn't, the skill opens the tab and says the request was not handed over, rather than typing it in.

## Sessions on another host

The plugin is needed on the machine whose Rex reads your `init.lua`, and the CLI on every machine a session runs on, found on its PATH. They are the same machine unless you open sessions on another host; then install the CLI there too, of the same version. If the two can't work together, the plugin stops and says which one to update.

## Verifying a release

Each archive of a release, and its checksums file, comes with a [build provenance attestation](https://docs.github.com/en/actions/security-for-github-actions/using-artifact-attestations/using-artifact-attestations-to-establish-provenance-for-builds) made by the release workflow. Check that an archive you downloaded was built by that workflow from this repository with the [GitHub CLI](https://cli.github.com/manual/gh_attestation_verify):

```bash
gh attestation verify rex-workspaces_darwin_arm64.tar.gz \
  --repo babarot/rex-workspaces \
  --signer-workflow babarot/rex-workspaces/.github/workflows/release.yaml \
  --source-ref refs/heads/main
```

A checksum taken from the same release only shows that the download matches that release; the attestation also shows that the archive was built by this repository's release workflow, not uploaded from somewhere else. Releases before the first one with attestations have none.
