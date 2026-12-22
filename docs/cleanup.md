# Cleaning up

When a worktree is removed, when it is kept, and what the checks can't see. The short version is in the [README](../README.md#closing-a-tab-is-safe).

## When a worktree is removed

Each session has a watcher, a `rex-workspaces watch` process the actions start. When a worktree's tab is closed and all its panes have been freed, it removes the worktree, and the branch it was made on, if all of these hold:

- rex-workspaces made it.
- Nothing is uncommitted, and no file is marked `assume-unchanged` or `skip-worktree`.
- Its commits are all on another branch or a remote branch.
- No process is running in it, and nobody has locked it (`git worktree lock`).

Otherwise it is kept, and you get a notification saying why, which the picker shows too. A worktree rex-workspaces didn't make is kept without either. Closing a tab and bringing it back with Undo Close keeps it: nothing is removed until Rex lets the tab go. Restarting Rex or closing a session removes nothing; the worktrees are left without a tab.

`workspaces_finish` checks the same things first, leaving out the processes in the tab's own panes, and closes the tab only if nothing keeps the worktree. Those processes end with the tab, without asking: an agent in the middle of an answer, or an editor with unsaved changes, included.

The branch is kept when a commit is only on it, or when it is checked out elsewhere. If the branch that held its last commit moved while the worktree was being removed, the commit is kept under `refs/rex-workspaces/kept/<id>`.

## What this doesn't protect

- Files Git ignores (`node_modules`, build output, `.env`) are removed with the worktree.
- Only processes whose working directory is in the worktree count. A process outside it with files open inside isn't seen.
- On another branch is not the same as pushed.
- After a squash merge, the original commits are on no branch, so the worktree is kept even though the work is done.
- A commit made from outside (`git -C <worktree> commit`) in the moment between reading the worktree's HEAD and removing it can be lost; Git can't hold the worktree still for that.
- The branch is told to be the one rex-workspaces made by its reflog. When reflog entries expire (`gc.reflogExpire`, 90 days by default), an old worktree's branch is kept rather than removed.
