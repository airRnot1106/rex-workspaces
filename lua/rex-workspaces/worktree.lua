-- Worktrees, through the rex-workspaces CLI, which makes them, keeps what is
-- known of each, and removes them; and the panes that run in them.
local host = require("rex-workspaces.host")

local M = {}

-- What the CLI exits with when it can't do what it was asked, as it says
local USAGE, TAKEN, BUSY, NOT_OURS, PROTOCOL_DIFFERS = 2, 3, 4, 5, 6

-- The version of what this plugin and the CLI agree on, as protocol in the
-- CLI's main.go: the two must be equal. Every call starts with it, so a CLI
-- of another number refuses the call before it reads anything else.
M.PROTOCOL = 1

-- Where the CLI is, and where the worktrees go: set by setup.
M.bin = "rex-workspaces"
M.root = "~/.rex/worktrees"

-- Ends the action when the CLI speaks another protocol, saying which of the
-- two to bring in line. A CLI from before the protocol (v0.1.0) takes
-- --protocol for a command it doesn't know.
local function check_protocol(out, code)
  local theirs
  if code == PROTOCOL_DIFFERS then
    theirs = tonumber(out:match("speaks protocol (%d+)%s*$"))
  elseif code == USAGE and out:find('unknown command "--protocol"', 1, true) then
    theirs = 0
  end
  if theirs == nil then return end
  local version = out:match("this CLI %((%S+)") or "v0.1.0"
  if theirs < M.PROTOCOL then
    host.fail(("the CLI on the session's host (%s) is older than this plugin; install the plugin's version of rex-workspaces there")
      :format(version))
  end
  host.fail(("the CLI on the session's host (%s) is newer than this plugin; update the plugin to %s")
    :format(version, version))
end

-- Runs the CLI on the session's host. Returns what it printed, decoded, or
-- nil, the error and the exit code.
function M.cli(...)
  local out, err, code = host.run{ M.bin, "--protocol", tostring(M.PROTOCOL), ... }
  if out == nil then
    check_protocol(err or "", code)
    return nil, err, code
  end
  local ok, decoded = pcall(rex.json.decode, out)
  if not ok then return nil, "unexpected output from " .. M.bin .. ": " .. out end
  return decoded
end

local function must(result, err)
  if result == nil then host.fail(err) end
  return result
end

-- The root with ~ as the home directory of the session's host, once.
local root
local function the_root()
  root = root or host.expand(M.root)
  return root
end
M.root_dir = the_root

-- The repository that contains dir: its main checkout (root), owner/repo
-- (repo), and its worktrees, each with what the CLI knows of it (path, id,
-- branch, owned, label, tab, session, opening, kept). Returns nil and the
-- reason when dir is in none.
function M.repo(dir)
  return M.cli("list", "-C", dir)
end

-- The worktree a layout is given: id, name (what its tab is called), path,
-- branch, root (the main checkout), repo (owner/repo) and whether it was open
-- before (reopened).
local function wt_of(place, name, reopened)
  return { id = place.id, name = name or place.id, path = place.path, branch = place.branch,
    root = place.root, repo = place.repo, reopened = reopened }
end

-- What is wrong with a name typed for a worktree, or nil. It only names its
-- tab, so anything goes but an empty one.
function M.name_problem(name)
  if #name > 64 then return "use at most 64 characters" end
  if name:find("[%c]") then return "use no control characters" end
end

-- Opens a tab for a new worktree, made from base. build(wt) returns its
-- layout and is called before anything is made; open(wt, layout) makes the
-- tab and returns its window_id and session_id. Returns wt, the window_id and
-- the session_id.
function M.create(dir, name, base, build, open)
  for _ = 1, 5 do
    local place = must(M.cli("where", "-C", dir, "--root", the_root()))
    local wt = wt_of(place, name, false)
    local layout = build(wt)
    local made, err, code = M.cli("create", "-C", dir, "--root", the_root(), "--id", place.id,
      "--base", base, "--label", wt.name)
    if made then return wt, M.finish_opening(wt, made.op, layout, open) end
    if code ~= TAKEN then host.fail(err) end
    -- Somebody took the ID since: pick another
  end
  host.fail("can't find a free ID for the worktree")
end

-- Opens a tab for a worktree that is there. entry is as M.repo lists it.
function M.reopen(repo, entry, build, open)
  local place = { id = entry.id, path = entry.path, branch = entry.branch, root = repo.root, repo = repo.repo }
  local wt = wt_of(place, entry.label, true)
  local layout = build(wt)
  local marked, err, code = M.cli("reopen", "--path", entry.path)
  if marked == nil then
    host.fail(code == BUSY and ("a tab is being opened for " .. wt.name .. " already") or err)
  end
  return wt, M.finish_opening(wt, marked.op, layout, open)
end

-- The Rex server's instance, recorded with the tab so that a restarted server
-- can be told from the one that opened it.
local function instance()
  local status = rex.call("server.status", {})
  return status and status.instance_id or ""
end

-- Makes the tab of a worktree marked as being opened by op, and records it.
-- While the mark is there, the worktree is not judged; a mark that has been
-- replaced (the opening took too long) means the worktree is no longer ours
-- to give a tab. Returns the tab's window_id and its session_id.
function M.finish_opening(wt, op, layout, open)
  local _, err, code = M.cli("check", "--path", wt.path, "--op", op)
  if code == NOT_OURS then host.fail("the worktree " .. wt.name .. " was opened elsewhere meanwhile") end
  if err then host.fail(err) end

  local ok, window_id, session_id = pcall(open, wt, layout)
  if not ok then
    M.cli("cancel", "--path", wt.path, "--op", op)
    error(window_id, 0)
  end
  local _, done_err, done_code = M.cli("done", "--path", wt.path, "--op", op, "--tab", window_id,
    "--session", session_id or "", "--instance", instance())
  if done_code == NOT_OURS then
    host.fail("the worktree " .. wt.name .. " was opened elsewhere meanwhile; this tab is not recorded")
  end
  if done_err then host.fail(done_err) end
  return window_id, session_id
end

-- Makes sure the session's tabs are watched, so that a worktree is reclaimed
-- when its tab is closed: starts the CLI's watcher unless one of its version
-- runs. A failure is logged and doesn't stop the action, which has done what
-- was asked.
function M.watch(root, session_id)
  local _, err = M.cli("watch", "--detach", "-C", root, "--session", session_id)
  if err then rex.log("rex-workspaces: can't watch " .. session_id .. ": " .. err) end
end

-- Finishes the worktree open in a tab: if nothing in it but the tab's own
-- panes keeps it, closes the tab, and the session's watcher removes it as it
-- does any closed tab. Otherwise leaves the tab, and returns why. ttys are the
-- terminals of the tab's panes, whose processes end with it.
function M.finish(root, session_id, window_id, path, ttys)
  local args = { "judge", "--path", path }
  for _, t in ipairs(ttys) do
    args[#args + 1] = "--ignore-tty"
    args[#args + 1] = t
  end
  local verdict = must(M.cli((table.unpack or unpack)(args)))
  if verdict.result ~= "removable" then return verdict.reason or verdict.result end
  -- Closed with nobody to see it, the tab would be left alone as tabless
  must(M.cli("watch", "--detach", "-C", root, "--session", session_id, "--seen", window_id))
end

-- A pane in the worktree. command is a list, or a string for sh; without it
-- the pane is your shell. opts.label labels the pane, so that whoever opened
-- the tab finds it by that in the action's result (agent).
function M.pane(wt, command, opts)
  if type(command) == "string" then command = { "sh", "-c", command } end
  return rex.layout.block{
    flavor = host.SHELL,
    label = opts and opts.label,
    options = { cwd = wt.path, command = command },
  }
end

return M
