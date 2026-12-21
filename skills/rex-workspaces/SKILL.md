---
name: rex-workspaces
description: Hand a piece of work to a new agent in another repository, through rex-workspaces in Rex. Opens a worktree tab in that repository's Rex session, with the request as the agent's first prompt, checks once that it got there, and reports where the tab is, without waiting for the work. Use when the user asks to have another repository do something ("ask <repo> to ...", "open a tab in <repo> for this", "have <repo> do this"). Not for reaching an agent that is already working on something, which this skill does not do.
argument-hint: "[repository] [request]"
---

# rex-workspaces

Arguments: `$ARGUMENTS`

rex-workspaces keeps a Rex session per repository, named `owner/repo`, and a tab per worktree in it, laid out with an agent already running. This skill makes such a tab for a request that belongs to another repository and gives the request to the agent there as its first prompt. The work then goes on in that tab; this session goes on with its own.

It needs the Rex server this shell talks to, and rex-workspaces loaded in its `init.lua`. If `rex do workspaces_repos` fails because there is no such action, say that rex-workspaces is not loaded (or is older than this skill) and stop. Do not do the work here instead.

## 1. Find the repository

```sh
rex do workspaces_repos --json | jq -c '.repos[]'
```

Each entry has `path` (the main checkout), `name` (`owner/repo`, the name of its session) and `open` (whether its session is open, with its `session_id`). Match what the user said against `name` and `path`.

- One match: that is the repository.
- Several: ask the user which, with the paths (with AskUserQuestion, where the agent has it). Entries with the same `name` are clones of one repository and share its session; the worktree is made from the clone you pick.
- None: say so and stop.
- The action fails with `no repos option`: the plugin was set up without a list. Use a path the user gave, if it is a Git repository; otherwise ask the user for the path (with AskUserQuestion, where the agent has it).

If it is the repository this session works in, ask the user whether a new tab is really wanted (with AskUserQuestion, where the agent has it): the work could be done here.

## 2. Write the request

The new agent knows nothing of this conversation. It gets the request as the first message of its session, as if the user had typed it, so write it as the user's words to that agent, in the language the user talks to you in, and so that it can be read on its own:

```markdown
<First line: what to do, in one sentence>

## Background
<Why it is needed, and what the other side can't see from its own repository. Paths in this repository in full>

## Request
<What to do: what the other side may decide for itself, and the constraints from this side>

## Done when
<What finished looks like>

## Where this came from
<The conversation this was taken out of: this repository, the directory this session works in, and the session's ID and record when the agent has one. Read it when the background above is not enough>
```

- The first line is what the work is: the agent may name its session after it, and it is what the user sees first in the tab. Keep where it came from for the last section.
- Do not write who sends it or on whose behalf. It reaches the agent as the user's own message either way, so such a line changes nothing and only adds noise.
- Where this came from: give the repository (`owner/repo`) and the directory this session works in (its worktree). In Claude Code, also give the session's ID, `$CLAUDE_CODE_SESSION_ID`, and its record, `~/.claude/projects/*/<ID>.jsonl`; the record is on this machine only, so say which machine when the other session may run elsewhere. Other agents give whatever identifies their session, if anything.
- Do not write that the user approved what they did not. The new agent asks the user for what needs asking, under its own rules; leave commits, pushes, PRs and releases to them unless the user said otherwise.
- Write it to a file in a temporary directory, not into a command line, so nothing in it is quoted or expanded.

## 3. Open the tab

Pick a short name for the tab (`fix-login-redirect`): it is what the user sees on the tab and in the pickers. The worktree and its branch get an ID of their own.

```sh
jq -n --arg name "<tab name>" --arg repo "<path>" --rawfile prompt "<request file>" \
  '{name: $name, repo: $repo, vars: {prompt: $prompt}}' |
  rex do workspaces_open --args - --json
```

Run it once. It leaves what is on the user's screen alone, and prints the new tab: `path` (the worktree), `branch`, `session` (`owner/repo`), `session_id`, `window_id` and `panes`, each with `block_id` and `label`. If it fails, show the error and stop. Do not run it again: a tab may have been made before the failure (the error then says it is not recorded), and a second run makes another.

## 4. Check once that the request got there

The agent is the pane labeled `agent`:

```sh
jq -r '.panes[] | select(.label == "agent") | .block_id' <<<"$result"
```

If there is none, the layout labels no pane `agent`: tell the user where the tab is and that the request was not handed over, and stop.

Otherwise wait about ten seconds for the agent to start, then read its screen once:

```sh
rex capture -s "<session_id>" -b "<block_id>" --unwrap --trim | tail -40
```

- Text of the request is on screen as a message the agent took, or the agent is already working on it: it got there. The agent may show the request as rendered Markdown (headings without `#`, code without backticks), and its first lines may have scrolled away, so look for its words, not for an exact line.
- A question is on screen (whether to trust the repository, a login, any other prompt): the agent is waiting for the user. Do not answer it; tell the user to answer it in that tab. The request is passed on once it is answered.
- Neither, such as an empty input line: the layout may not pass `vars.prompt` to the agent, or the agent has not started yet. Say so, with where the tab is.

Never type the request into the pane (`rex send` or the like) to make up for any of these: reading a screen is not reliable enough to type into it.

## 5. Report

In one short message: the session (`session`), the tab's name, the worktree (`path`), the request's first line, and what step 4 found. Do not wait for the work to finish.
