#!/bin/sh
# The status line of the demo's Claude Code: the repository, the branch and
# the model, as someone might have it
cat >/dev/null
branch=$(git branch --show-current 2>/dev/null)
# A worktree's repository is where its common .git directory is
repo=$(basename "$(dirname "$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)")")
printf '\033[38;5;111m%s\033[0m \033[38;5;244mon\033[0m \033[38;5;150m%s\033[0m \033[38;5;244m·\033[0m \033[38;5;180mOpus 5.5\033[0m' \
  "$repo" "$branch"
