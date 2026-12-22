# rex-workspaces

A Rex plugin (`lua/`) and a CLI (Go) that open a session per Git repository and a tab per worktree. Losing someone's work is the worst thing it can do: a worktree is removed only once its work is all in Git elsewhere, and when that can't be told, it is kept.

## Checking a change

- `mise run test` (Go), `mise run test:lua` (the plugin, against the CLI built from here) and `mise run lint` are what CI runs. Run the ones your change touches.
- `test:lua` needs LuaJIT or Lua 5.1. Without one: `nix shell nixpkgs#luajit -c test/run.sh`.
- The tests stand in for Rex (`test/support.lua`), so passing them does not show that Rex behaves that way. Say so when you did not try a change in Rex itself.

## Support for older versions of Rex

- Mark code that is there only for older Rex servers with `compat(rex<X.Y.Z): why, and what to drop`, in a comment. `X.Y.Z` is the first server version that does not need it; look it up in [Rex's changelog](https://www.superlogical.com/rex/changelog) (the server's version, not the app's).
- Mark every place that goes with it: each branch and caller, scripts, and tests. The reason goes on one of them; the others need only `compat(rex<X.Y.Z)`. `mise run lint` finds marks that can go, but not code without a mark, which would then stay for good.
- Branch on the feature itself (`if rex.exec.session`), not on the version, so that previews work too.
- `MIN_REX` is the oldest server supported. Raising it drops support for users, so ask first.
