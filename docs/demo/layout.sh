# shellcheck shell=sh
# The panes of a worktree's tab in the demo, sourced by shoot.sh.
#
# The plugin opens a worktree's tab with the layout its setup gives
# (workspaces.setup{ layout = ... }), or with Claude Code beside a shell. A
# tab laid out as someone really works shows better what the plugin is for,
# so the demo copies one: this file mirrors the layout in babarot/dotfiles
# (home/.config/rex), Claude Code and reviewr side by side over a shell. It
# is one person's taste, not the plugin's; change it to show another.
#
# lay_out WORKTREE BLOCK adds the panes around BLOCK, the Claude Code that
# shoot.sh has started in WORKTREE. r runs rex in the demo's session.

lay_out() {
  # reviewr is Herdr's companion; where it is missing, its pane is a shell
  reviewr='command -v herdr-reviewr >/dev/null && exec herdr-reviewr; exec "$SHELL"'
  r split -b "$2" -c "$1" --split=below --ratio 33 --focus=false >/dev/null
  r split -b "$2" -c "$1" --split=right --ratio 50 --focus=false -- sh -c "$reviewr" >/dev/null
}
