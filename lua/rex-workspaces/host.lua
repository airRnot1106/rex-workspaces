-- Running things on the machine that hosts the session, which may not be the
-- one this runs on.
local scripts = require("rex-workspaces.scripts")

local M = {}

-- The flavor of a block that runs a shell or a command.
M.SHELL = "com.superlogical.terminal.shell"

-- Ends the action with an error, shown without a position.
function M.fail(message) error("rex-workspaces: " .. message, 0) end

-- Run a command on the session's host. Returns trimmed output, or nil, the
-- error text and the exit code.
-- compat(rex<1.0.2): without rex.exec.session, the action hands a remote
-- session over (M.hand_over) before it gets here, so rex.exec, which runs on
-- this machine, is then the same host. Drop the rex.exec branch.
function M.run(argv)
  local r, err, out
  if rex.exec.session then
    r, err = rex.exec.session(argv, { timeout = 20 })
    out = r and r.output:gsub("\r", "")
  else
    r, err = rex.exec(argv, { timeout = 20 })
    out = r and (r.ok and r.stdout or r.stderr)
  end
  if r == nil then return nil, err or (argv[1] .. " did not run") end
  out = out:gsub("%s+$", "")
  if not r.ok then return nil, out, r.code end
  return out
end

function M.git(dir, ...) return M.run{ "git", "-C", dir, ... } end

-- The directory of the program running in the focused pane. Asked from the
-- process, as the terminal's pwd is empty without shell integration.
function M.pane_dir()
  local p, err = rex.block.call("com.superlogical.terminal", "process", {})
  if p == nil then M.fail(err or "can't read the focused pane") end
  local dir = (p.foreground and p.foreground.cwd) or (p.child and p.child.cwd)
  if not dir then M.fail("can't tell the focused pane's directory") end
  return dir
end

function M.exists(path) return M.run{ "test", "-d", path } ~= nil end

-- What is at a path that is no repository's, as Git says (not by the words
-- of its error).
local LOOK = [[
d=$1
if [ -e "$d" ] || [ -L "$d" ]; then
  [ -d "$d" ] && cd "$d" || { echo other; exit 0; }
  if [ -e .git ] || git rev-parse --git-dir >/dev/null 2>&1; then echo git; exit 0; fi
  printf 'plain\t%s\n' "$(pwd -P)"
  exit 0
fi
p=$(dirname "$d")
while [ ! -d "$p" ]; do p=$(dirname "$p"); done
if git -C "$p" rev-parse --git-dir >/dev/null 2>&1; then echo inside; else echo missing; fi
]]

-- Returns "plain" and its real path for a directory in no repository,
-- "missing" when nothing is there and it would be in none, "inside" when it
-- would be in one, "git" for something Git takes for a repository, and
-- "other" for what is no directory or can't be entered.
function M.look(path)
  local out, err = M.run{ "sh", "-c", LOOK, "rex-workspaces", path }
  if out == nil then M.fail("can't look at " .. path .. ": " .. tostring(err)) end
  local state, real = out:match("^(%a+)\t?(.*)$")
  return state, real ~= "" and real or nil
end

-- Makes a directory, and returns its real path.
function M.make_dir(path)
  local real, err = M.run{ "sh", "-c", [[mkdir -p "$1" && cd "$1" && pwd -P]], "rex-workspaces", path }
  if real == nil then M.fail("can't make " .. path .. ": " .. tostring(err)) end
  return real
end

-- A typed path, with ~ as the home directory of the session's host.
function M.expand(path)
  if path ~= "~" and path:sub(1, 2) ~= "~/" then return path end
  return (M.run{ "sh", "-c", [[printf %s "$HOME"]] } or "~") .. path:sub(2)
end

-- Whether the session is on another machine and nothing can be run there
-- from here.
-- compat(rex<1.0.2): rex.exec.session is missing. Drop this, M.hand_over,
-- hand-over.sh, and what the actions do with them.
function M.needs_hand_over(ctx) return ctx.server ~= nil and not rex.exec.session end

-- Runs an action there instead, as hand-over.sh says.
-- compat(rex<1.0.2)
function M.hand_over(ctx, label, dir, ...)
  local block, err = rex.session.new_block{
    flavor = M.SHELL,
    label = label,
    options = { cwd = dir, command = { "sh", "-c", scripts["hand-over.sh"], "rex-workspaces",
      ctx.block_id or "", label, ... } },
  }
  if block == nil then M.fail(err or "can't run on the session's host") end
  return { block_id = block.block_id }
end

return M
