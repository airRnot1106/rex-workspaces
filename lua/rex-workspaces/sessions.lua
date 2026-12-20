-- Sessions, one per repository, their tabs, and what goes on in them.
local host = require("rex-workspaces.host")

local M = {}

-- Your own repositories' directory (~/src/github.com/you), set by setup: its
-- name is the owner a bare name is made under, and its parent holds a
-- directory per owner. nil when not set.
M.home = nil

-- The parent of M.home, as set and with its links resolved (once): a list of
-- one or two, empty without M.home.
local roots
local function owner_roots()
  if roots then return roots end
  roots = {}
  local parent = M.home and host.expand(M.home):gsub("/+$", ""):match("^(/.+)/[^/]+$")
  if parent then
    roots[1] = parent
    local real = host.run{ "sh", "-c", [[cd "$1" 2>/dev/null && pwd -P]], "rex-workspaces", parent }
    if real and real ~= "" and real ~= parent then roots[2] = real end
  end
  return roots
end

function M.set_home(home)
  M.home, roots = home, nil
end

-- owner/repo of a directory right under one in the owner roots.
local function by_place(dir)
  for _, r in ipairs(owner_roots()) do
    local rest = dir:sub(1, #r + 1) == r .. "/" and dir:sub(#r + 2)
    if rest and rest:match("^[^/]+/[^/]+$") then return rest end
  end
end

-- The session for a repository: owner/repo of its origin, the same for every
-- clone; without one, owner/repo of where it is under M.home's parent, or else
-- the directory's name. A directory that is no repository goes by the same.
function M.label(root)
  return M.label_by(root, host.git(root, "remote", "get-url", "origin"))
end

-- The same, given the URL of root's origin (nil or "" without one).
function M.label_by(root, url)
  local label = url and url:gsub("/+$", ""):gsub("%.git$", ""):match("[:/]([^:/]+/[^:/]+)$")
  return label or by_place(root) or root:match("([^/]+)$")
end

-- Asks each repository for its origin, several at a time
local ORIGINS = [[
[ $# -eq 0 ] || printf '%s\0' "$@" | xargs -0 -n 1 -P 16 sh -c \
  'printf "%s\t%s\n" "$1" "$(git -C "$1" remote get-url origin 2>/dev/null)"' rex-workspaces
exit 0
]]

-- The labels of many repositories, by path, in one command: what M.label
-- says of each.
function M.labels(paths)
  local argv = { "sh", "-c", ORIGINS, "rex-workspaces" }
  for _, path in ipairs(paths) do argv[#argv + 1] = path end
  local out, err = host.run(argv)
  if out == nil then host.fail("can't read the repositories' origins: " .. tostring(err)) end
  local urls = {}
  for path, url in out:gmatch("([^\t\n]+)\t([^\n]*)") do urls[path] = url end
  local found = {}
  for _, path in ipairs(paths) do found[path] = M.label_by(path, urls[path] ~= "" and urls[path] or nil) end
  return found
end

-- Where a typed repository is: a full path (~ is the home directory), or
-- under M.home's parent, a name for one of your own or owner/name. Returns
-- the path, or nil and why not.
function M.place(typed)
  if typed == "~" or typed:sub(1, 1) == "/" or typed:sub(1, 2) == "~/" then
    return (host.expand(typed):gsub("(.)/+$", "%1"))
  end
  local parts = {}
  for part in (typed .. "/"):gmatch("([^/]*)/") do parts[#parts + 1] = part end
  for _, p in ipairs(parts) do
    if p == "" or p == "." or p == ".." then return nil, "not a name or a full path: " .. typed end
  end
  if #parts > 2 then return nil, "type a name, owner/name or a full path: " .. typed end
  local root = owner_roots()[1]
  if not root then return nil, "type a full path, or set repo_home to open " .. typed end
  local owner = #parts == 2 and parts[1] or M.home:gsub("/+$", ""):match("([^/]+)$")
  return root .. "/" .. owner .. "/" .. parts[#parts]
end

-- The session of a repository, or nil when it is not open.
function M.find(label)
  local listed, err = rex.call("session.list", {})
  if listed == nil then host.fail(err or "can't list the sessions") end
  for _, s in ipairs(listed.sessions or {}) do
    if s.label == label then return s.session_id end
  end
end

-- The sessions that are open, by label. Of two with the same label, the
-- first, as M.find finds it.
function M.ids()
  local listed, err = rex.call("session.list", {})
  if listed == nil then host.fail(err or "can't list the sessions") end
  local found = {}
  for _, s in ipairs(listed.sessions or {}) do
    if s.label and s.label ~= "" and not found[s.label] then found[s.label] = s.session_id end
  end
  return found
end

-- The label of a session, or nil when it has none.
function M.label_of(session_id)
  local listed = rex.call("session.list", {})
  for _, s in ipairs(listed and listed.sessions or {}) do
    if s.session_id == session_id then return s.label ~= "" and s.label or nil end
  end
end

-- The directory of the program running in a pane of a session, or nil when
-- it can't be told.
function M.pane_dir(session_id, block_id)
  local p = rex.block.call("com.superlogical.terminal", "process", { session_id = session_id, block_id = block_id })
  return p and ((p.foreground and p.foreground.cwd) or (p.child and p.child.cwd))
end

-- The repository's session, made with a shell in the main checkout when
-- there is none.
function M.open(root)
  local label = M.label(root)
  local found = M.find(label)
  if found then return found, label end
  local made, err = rex.call("session.create", {
    label = label,
    initial_windows = { {
      layout = rex.layout.block{ flavor = host.SHELL, options = { cwd = root } },
    } },
  })
  if made == nil then host.fail(err or "can't create the session") end
  return made.session_id, label
end

-- Calls a rex.session function for a session that may not be the action's
-- own. An app is attached to every session; `rex do` only to its own.
function M.attached(method, args)
  local result, err = method(args)
  if result == nil and tostring(err):find("not attached", 1, true) then
    rex.call("session.attach", { session_id = args.session_id })
    result, err = method(args)
  end
  return result, err
end

-- The sessions of the repositories that are open, by path. Asking Git for
-- every repository's label takes too long, so only those that end in the name
-- of a session are asked.
function M.of(paths)
  local found = {}
  local listed = rex.call("session.list", {})
  for _, s in ipairs(listed and listed.sessions or {}) do
    for _, path in ipairs(paths) do
      if s.label and s.label ~= "" and ("/" .. path):sub(-#s.label - 1) == "/" .. s.label
        and M.label(path) == s.label then
        found[path] = s.session_id
      end
    end
  end
  return found
end

-- The tabs of a session, by window_id, each with its window_id and label.
-- Also returns all the panes of the session, each with its window_id and
-- block_id, and how many tabs it has.
function M.tabs(session_id)
  local tabs, panes = {}, {}
  local view = M.attached(rex.session.view, { session_id = session_id })
  for _, w in ipairs(view and view.windows or {}) do
    tabs[w.window_id] = { window_id = w.window_id, label = w.label }
    for _, layer in ipairs(w.layers) do
      for _, b in ipairs(layer.blocks) do
        panes[#panes + 1] = { window_id = w.window_id, block_id = b.block_id }
      end
    end
  end
  return tabs, panes, #(view and view.windows or {})
end

-- What the program in some panes of M.tabs is doing: of several, the one
-- that wants a look the most (rank 1). nil when none says. Claude Code, Codex
-- and Copilot CLI report it, as can any program that speaks Rex's Program
-- Status Protocol; there is no telling a coding agent from the others, so all
-- that give a name count, as they do in Rex's own tabs. One without a name is
-- a bare progress bar. Has rank, app (nil for Claude Code, which goes without
-- saying here), word, and message, the program's own words, if any.
local STATES = {
  blocked = { word = "waiting", rank = 1 },
  error = { word = "error", rank = 2 },
  done = { word = "done", rank = 3 },
  working = { word = "working", rank = 4 },
  idle = { word = "idle", rank = 5 },
}
M.IDLE = STATES.idle.rank

local function state_in(session_id, panes, wanted)
  local found
  for _, pane in ipairs(panes) do
    local status = wanted(pane.window_id) and rex.block.call("com.superlogical.terminal",
      "program_status", { session_id = session_id, block_id = pane.block_id })
    for _, r in ipairs(status and status.records or {}) do
      local state, app = STATES[r.state], r.effective_app or r.app
      if state and app and app ~= "" and (not found or state.rank < found.rank)
        -- What it last said stays in the pane after it ends
        and (not r.owner or host.run{ "kill", "-0", tostring(r.owner.pid) }) then
        found = { word = state.word, rank = state.rank, app = app ~= "claude-code" and app or nil,
          message = r.msg ~= "" and r.msg or nil }
      end
    end
  end
  return found
end

-- The state in a tab.
function M.tab_state(session_id, window_id, panes)
  return state_in(session_id, panes, function(w) return w == window_id end)
end

-- The state outside the worktrees' tabs (a set of window_ids), which is in
-- the main checkout.
function M.main_state(session_id, taken, panes)
  return state_in(session_id, panes, function(w) return not taken[w] end)
end

-- The terminals of a tab's panes (ttys001), as ps names them. A pane whose
-- terminal can't be told is left out, so its processes count as others'.
function M.ttys(session_id, window_id)
  local _, panes = M.tabs(session_id)
  local ttys = {}
  for _, pane in ipairs(panes) do
    local p = pane.window_id == window_id and rex.block.call("com.superlogical.terminal", "process",
      { session_id = session_id, block_id = pane.block_id })
    local pid = p and p.child and p.child.pid
    local tty = pid and host.run{ "ps", "-o", "tty=", "-p", tostring(pid) }
    if tty and tty ~= "" and tty ~= "??" then ttys[#ttys + 1] = tty end
  end
  return ttys
end

-- The tab a pane is in.
function M.tab_of(session_id, block_id)
  local _, panes = M.tabs(session_id)
  for _, pane in ipairs(panes) do
    if pane.block_id == block_id then return pane.window_id end
  end
end

-- Closes a tab for good: with no undo, its panes are freed at once.
function M.close_tab(session_id, window_id)
  local _, err = rex.call("session.close_window", { session_id = session_id, window_id = window_id })
  if err then host.fail(err) end
end

-- Opens a tab. Returns its window_id.
function M.new_tab(session_id, label, layout)
  local w, err = M.attached(rex.session.new_window, {
    session_id = session_id, window_label = label, layout = layout,
  })
  if w == nil then host.fail(err or "can't open a tab") end
  return w.window_id
end

-- The panes of a tab, each with its block_id and label, as Rex lists them.
-- A layout labels a pane to be found by it here (agent).
function M.panes(session_id, window_id)
  local panes = {}
  local view = M.attached(rex.session.view, { session_id = session_id })
  for _, w in ipairs(view and view.windows or {}) do
    if w.window_id == window_id then
      for _, layer in ipairs(w.layers) do
        for _, b in ipairs(layer.blocks) do
          panes[#panes + 1] = { block_id = b.block_id, label = b.label }
        end
      end
    end
  end
  return panes
end

-- Whether a client has a screen to show things on. `rex do` runs an action as
-- a client of its own, a cli, which has none: what it is asked to show is not
-- delivered, and the command fails after the action has done its work. When
-- the client can't be asked, it is taken for an app, as before.
local function is_app(client_id)
  local found = rex.call("client.inspect", { client_id = client_id })
  local kind = found and found.client and found.client.info and found.client.info.kind
  return found == nil or kind == "app"
end

-- Show a session, and a tab in it if given, in the app that ran the action.
-- An agent or a script has no app, and leaves what is on screen alone.
function M.show(ctx, session_id, window_id)
  if ctx.client_id and (window_id or session_id ~= ctx.session_id) and is_app(ctx.client_id) then
    rex.client.queue("session.select", { session_id = session_id, window_id = window_id })
  end
end

return M
