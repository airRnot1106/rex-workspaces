-- What the prompts show, and asking them.
local facts = require("rex-workspaces.facts")
local host = require("rex-workspaces.host")
local sessions = require("rex-workspaces.sessions")
local worktree = require("rex-workspaces.worktree")

local M = {}

-- The main checkout of the repository the focused pane is in, or nil. Not
-- being able to read the pane fails the action only when strict.
local function focused_repo(ctx, strict)
  if not ctx.block_id then return end
  local dir
  if strict then
    dir = host.pane_dir()
  else
    local ok, found = pcall(host.pane_dir)
    if not ok then return end
    dir = found
  end
  local repo = worktree.repo(dir)
  return repo and repo.root
end

-- The repositories the repos option prints, a path each.
function M.listed(repos)
  if type(repos) == "string" then
    -- A login shell, as the Rex server may have been started without your PATH
    repos = { "sh", "-c", [[exec "${SHELL:-sh}" -lc "$1"]], "rex-workspaces", repos }
  end
  local out, err = host.run(repos)
  if out == nil then host.fail("can't list the repositories: " .. err) end
  local paths = {}
  for path in out:gmatch("[^\n]+") do paths[#paths + 1] = path end
  return paths
end

-- The repositories to choose from: what the repos option prints, or without
-- it the one the focused pane is in (here).
local function choices(here, repos)
  if repos == nil then return here and { here } or {} end
  return M.listed(repos)
end

-- Asks for a worktree's name until it is a good one. typed is what the field
-- starts with. Returns "" to make one up, or nil when cancelled.
function M.ask_name(repo, typed)
  local problem = typed and worktree.name_problem(typed)
  while true do
    local why
    -- The title shares the line with what is typed, so it is kept short, and
    -- what varies in length goes to the row below
    typed, why = rex.ui.input{
      title = "Worktree",
      placeholder = "name (empty: make one up)",
      value = typed,
      confirm = problem and ("Try again: " .. problem) or ("Open in " .. repo),
    }
    if typed == nil then
      if why == "cancelled" then return end
      host.fail("can't ask for a name: " .. tostring(why))
    end
    problem = worktree.name_problem(typed)
    if not problem then return typed end
  end
end

-- The parts that are there, joined; nil when none is. They are arguments and
-- not a list, as a nil would end a list early.
local function join(separator, ...)
  local kept = {}
  for i = 1, select("#", ...) do
    local p = select(i, ...)
    if p and p ~= "" then kept[#kept + 1] = p end
  end
  return #kept > 0 and table.concat(kept, separator) or nil
end

-- Sorts rows: the one marked here first, then the open ones, then by the last
-- conversation, and the rest in the order they came in.
local function sort_rows(rows)
  for i, r in ipairs(rows) do r.order = i; r.here = r.here or false end
  table.sort(rows, function(a, b)
    if a.here ~= b.here then return a.here end
    if a.open ~= b.open then return a.open end
    if a.time ~= b.time then return (a.time or 0) > (b.time or 0) end
    return a.order < b.order
  end)
end

-- The worktrees of a repository whose tabs are open in the session, as
-- worktree.repo lists them, each with its tab. Also returns the set of those
-- tabs' window_ids.
local function open_worktrees(repo, tabs)
  local found, taken = {}, {}
  for _, e in ipairs(repo and repo.worktrees or {}) do
    local tab = e.tab and tabs[e.tab]
    if tab then
      found[#found + 1] = { entry = e, tab = tab }
      taken[tab.window_id] = true
    end
  end
  return found, taken
end

-- What a worktree is called: its tab's label while it is open, or else the
-- name it was opened with.
local function name_of(entry, tab)
  return (tab and tab.label ~= "" and tab.label) or entry.label or entry.id
end

-- The work going on in a session: the names of the worktrees open in it, and
-- the main checkout's branch if an agent runs there, the ones that want a look
-- first, with what the agent is doing unless idle. Also returns how many tabs
-- the session has.
local function work_in(path, branch, session_id)
  local tabs, panes, count = sessions.tabs(session_id)
  local open, taken = open_worktrees(worktree.repo(path), tabs)
  local work = {}
  local function add(name, state)
    local rank = state and state.rank or sessions.IDLE
    local doing = state and join(" ", state.app, rank < sessions.IDLE and state.word)
    work[#work + 1] = { text = name .. (doing and " (" .. doing .. ")" or ""), rank = rank, order = #work }
  end
  local main = sessions.main_state(session_id, taken, panes)
  if main then add(branch, main) end
  for _, o in ipairs(open) do
    add(name_of(o.entry, o.tab), sessions.tab_state(session_id, o.tab.window_id, panes))
  end
  table.sort(work, function(a, b)
    if a.rank ~= b.rank then return a.rank < b.rank end
    return a.order < b.order
  end)
  for i, w in ipairs(work) do work[i] = w.text end
  return #work > 0 and table.concat(work, ", ") or nil, count
end

-- The picker's items for the repositories, the one the focused pane is in
-- (here) first, so that Return alone goes there. At the end of a row is how
-- many tabs it has open, and when you last talked with an agent there; below
-- the name, the work going on, or else, for one that is open, the branch when
-- it is not the default one or has unpushed commits.
local function repo_items(paths, history, here)
  local places = {}
  for _, path in ipairs(paths) do
    places[#places + 1] = { path, "at", path }
    -- Where its worktrees go, guessed from where it is (src/<owner>/<repo>),
    -- as asking Git for every repository's remote takes too long
    local slug = path:match("([^/]+/[^/]+)$")
    if slug then places[#places + 1] = { path, "under", worktree.root_dir() .. "/" .. slug } end
    for _, dir in ipairs(history and history{ path = path, name = path:match("([^/]+)/*$") or path } or {}) do
      places[#places + 1] = { path, "at", dir }
      places[#places + 1] = { path, "under", dir }
    end
  end
  local times, agents = facts.conversations(host.run, places)
  local open = sessions.of(paths)

  local rows, looked_at = {}, {}
  for _, path in ipairs(paths) do
    rows[#rows + 1] = { path = path, open = open[path] ~= nil, time = times[path], here = path == here }
    -- Git takes too long for every repository, or for all you have talked
    -- about, so only for those open
    if open[path] then looked_at[#looked_at + 1] = path end
  end
  sort_rows(rows)

  local branches, now, items = facts.branches(host.run, looked_at), os.time(), {}
  for i, r in ipairs(rows) do
    local b = branches[r.path]
    local work, count
    if r.open then work, count = work_in(r.path, b and b.branch or "main checkout", open[r.path]) end
    items[i] = {
      id = r.path,
      title = r.path:match("([^/]+/[^/]+)$") or r.path,
      subtitle = work
        or (b and (not b.default or b.ahead > 0) and join(" · ", b.branch, b.apart) or nil),
      icon = r.open and "terminal" or "folder",
      detail = join(" · ", count and count .. (count == 1 and " tab" or " tabs"),
        r.time and join(" ", agents[r.path], facts.ago(r.time, now))),
    }
  end
  return items
end

-- The picker's items for a repository's worktrees: how far each is from the
-- default branch, and what the agent in it is doing, or when you last talked
-- with one there, or that it has no tab, or why it was kept when its tab
-- was closed. The icon tells them apart: a branch for one with a tab, a
-- folder for one without, a clock for one being opened, a package for one
-- kept. Also returns what it is doing in the main checkout.
local function worktree_items(repo, session_id)
  local places, paths, rows = {}, {}, {}
  local tabs, panes = sessions.tabs(session_id)
  local _, taken = open_worktrees(repo, tabs)
  for i, e in ipairs(repo.worktrees) do
    paths[i] = e.path
    places[i] = { e.path, "at", e.path }
    local tab = e.tab and tabs[e.tab]
    rows[i] = { entry = e, tab = tab, path = e.path, open = tab ~= nil }
  end
  local times, agents = facts.conversations(host.run, places)
  for _, r in ipairs(rows) do r.time = times[r.path] end
  sort_rows(rows)

  local branches, now, items = facts.branches(host.run, paths), os.time(), {}
  for i, r in ipairs(rows) do
    local state = r.open and sessions.tab_state(session_id, r.tab.window_id, panes) or nil
    local last, icon
    if r.open then
      last, icon = state and join(" ", state.app, state.word) or "open", "branch"
    elseif r.entry.opening then
      -- Being opened, or left so by an action that ended halfway: which, the
      -- mark's age tells when it is picked
      last, icon = "opening", "clock"
    else
      -- Picking it opens a tab for it
      last = join(" · ", "no tab", r.time and join(" ", agents[r.path], facts.ago(r.time, now)))
      icon = r.entry.kept and "package" or "folder"
    end
    local b = branches[r.path]
    items[i] = {
      id = r.path,
      title = name_of(r.entry, r.tab),
      subtitle = (state and state.message) or (r.entry.kept and "kept: " .. r.entry.kept)
        or (r.entry.branch ~= name_of(r.entry, r.tab) and r.entry.branch ~= "" and r.entry.branch or nil),
      icon = icon,
      detail = join(" · ", b and b.apart, last),
    }
  end
  return items, sessions.main_state(session_id, taken, panes)
end

-- What to do in a repository whose session is open: go there (first, so that
-- Return alone does it), open a worktree it has, or make one by typing its
-- name. repo is as worktree.repo lists it. Returns "" to go there, the entry
-- of a worktree it has, { name = ... } for a new one ("" to make up its
-- name), or nil when cancelled.
function M.ask_worktree(repo, session_id)
  local here = "/" -- an id can't be empty, and no worktree is at this path
  local items, main = worktree_items(repo, session_id)
  table.insert(items, 1, { id = here, title = "Go to the session", icon = "terminal",
    subtitle = main and main.message, detail = main and join(" ", main.app, main.word) })
  local name = repo.repo:match("([^/]+)$") or repo.repo
  local answer, why = rex.ui.pick{
    title = name,
    placeholder = "New worktree's name",
    allow_other = true,
    items = items,
  }
  if answer == nil then
    if why == "cancelled" then return end
    host.fail("can't ask for a worktree: " .. tostring(why))
  end
  if answer == here then return "" end
  if type(answer) ~= "table" then
    for _, e in ipairs(repo.worktrees) do
      if e.path == answer then return e end
    end
    host.fail("no worktree at " .. tostring(answer))
  end
  if answer.text == "" then return "" end
  if worktree.name_problem(answer.text) then
    local typed = M.ask_name(name, answer.text)
    return typed and { name = typed }
  end
  return { name = answer.text }
end

-- Whether to make a directory that is not there, to open a session in.
function M.ask_make(path)
  -- With ~ for the home directory, as the row is cut short when long
  local home = host.expand("~")
  local shown = path:sub(1, #home + 1) == home .. "/" and "~" .. path:sub(#home + 1) or path
  local answer, why = rex.ui.pick{
    title = "New directory",
    items = { { id = "make", title = shown, subtitle = "Make it and open a session in it", icon = "plus" } },
  }
  if answer == nil then
    if why == "cancelled" then return false end
    host.fail("can't ask whether to make it: " .. tostring(why))
  end
  return answer == "make"
end

-- Which repository, of those opts name or any typed, as sessions.place reads
-- it. Returns the path, or nil when cancelled.
function M.ask_repo(ctx, opts)
  local here = focused_repo(ctx, opts.repos == nil)
  local answer, why = rex.ui.pick{
    title = "Repository",
    placeholder = "Filter, or type a path",
    allow_other = true,
    items = repo_items(choices(here, opts.repos), opts.history, here),
  }
  if answer == nil then
    if why == "cancelled" then return end
    host.fail("can't ask for a repository: " .. tostring(why))
  end
  if type(answer) ~= "table" then return answer end
  if answer.text == "" then return end
  local path, err = sessions.place(answer.text)
  if path == nil then host.fail(err) end
  return path
end

return M
