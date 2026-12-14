-- rex-workspaces: a Rex session per repository, and in it a tab per Git
-- worktree, laid out as you like: an agent, a shell, an editor.
--
-- A session is named after its repository (owner/repo) and starts with a
-- shell in the main checkout. Both actions find it by that name or make it,
-- so a worktree lands in its repository's session wherever it is asked for.
--
-- The worktrees are made by the rex-workspaces CLI, outside the repository
-- (<root>/<owner>/<repo>/<id>), each on a branch of its own named after an ID
-- made up for it; the name you type only names its tab. The CLI keeps which
-- tab each is open in, and removes a worktree it made once its work is all in
-- Git elsewhere. Nothing that runs in the tab, an agent included, decides
-- when a worktree goes.
--
-- host.lua runs commands where the session is, worktree.lua and sessions.lua
-- look after those two, picker.lua asks, with what facts.lua finds out, and
-- scripts/ holds what runs outside Rex.
local host = require("rex-workspaces.host")
local picker = require("rex-workspaces.picker")
local sessions = require("rex-workspaces.sessions")
local worktree = require("rex-workspaces.worktree")

local M = {}

-- A pane in the worktree, for layouts.
M.pane = worktree.pane

-- Claude Code, then your shell in its place: Rex closes a pane when its
-- program ends, so without the shell, quitting Claude Code closes the pane.
local AGENT = [[claude "$@"; exec "${SHELL:-/bin/sh}" -l]]

-- Claude Code, given wt.vars.prompt as its first prompt, beside a shell. The
-- prompt is an argument of sh, not part of its script, so it is not expanded.
local function default_layout(wt)
  local prompt = wt.vars and wt.vars.prompt
  local agent = type(prompt) == "string" and prompt ~= "" and { "sh", "-c", AGENT, "sh", "--", prompt } or AGENT
  return rex.layout.horizontal(0.6, M.pane(wt, agent, { label = "agent" }), M.pane(wt))
end

-- opts.bin     the rex-workspaces CLI on the session's host ("rex-workspaces",
--              from PATH)
-- opts.root    where worktrees go, as <root>/<owner>/<repo>/<id>
--              ("~/.rex/worktrees")
-- opts.repos   command that prints the repositories to choose from, a path
--              per line: a string for your login shell, or a list. Without
--              it, only the focused pane's repository is offered; a path can
--              be typed either way
-- opts.repo_home
--              your own repositories' directory (~/src/github.com/you). A
--              name typed for a repository that is not there is then made in
--              it, and owner/name next to it; without it, only a full path is
--              made. A directory under its parent goes by owner/repo
--              without an origin as well
-- opts.history function(repo) returning more directories that conversations
--              about a repository were held in or under; repo has path and
--              name
-- opts.base    what a new branch starts from, in the main checkout ("HEAD")
-- opts.layout  function(wt) returning a rex.layout; wt has id, name (its
--              tab's), path, branch, root (the main checkout), repo
--              (owner/repo), reopened (whether it was there before) and vars
--              (what workspaces_open was given as vars, else empty). Default:
--              claude, labeled agent and given vars.prompt, beside a shell;
--              its pane goes on as a shell when claude ends
function M.setup(opts)
  opts = opts or {}
  local base = opts.base or "HEAD"
  local layout = opts.layout or default_layout
  worktree.bin = opts.bin or worktree.bin
  worktree.root = opts.root or worktree.root
  sessions.set_home(opts.repo_home)

  -- The layout, given vars as well
  local function layout_with(vars)
    return function(wt)
      wt.vars = vars or {}
      return layout(wt)
    end
  end

  -- Makes the worktree's tab in the repository's session, and shows it.
  local function opener(ctx, root)
    return function(wt, built)
      local session_id = sessions.open(root)
      worktree.watch(root, session_id)
      local window_id = sessions.new_tab(session_id, wt.name, built)
      sessions.show(ctx, session_id, window_id)
      return window_id, session_id
    end
  end

  -- What the actions that open a worktree's tab return: the worktree, its
  -- session, the tab, and the tab's panes (block_id and label), for a script
  -- to find the pane to work in.
  local function result(path, branch, root, session_id, window_id)
    return { path = path, branch = branch, session = sessions.label(root), session_id = session_id,
      window_id = window_id, panes = sessions.panes(session_id, window_id) }
  end

  -- Makes a worktree and opens a tab for it. name names the tab; "" makes
  -- one up. Its branch starts from from, or base without it.
  local function new_worktree(ctx, root, name, vars, from)
    local wt, window_id, session_id = worktree.create(root, name ~= "" and name or nil, from or base, layout_with(vars),
      opener(ctx, root))
    return result(wt.path, wt.branch, root, session_id, window_id)
  end

  -- Goes to a worktree's tab, or opens one for it.
  local function open_worktree(ctx, repo, entry, vars)
    local session_id = sessions.open(repo.root)
    worktree.watch(repo.root, session_id)
    local tabs = sessions.tabs(session_id)
    if entry.tab and tabs[entry.tab] then
      sessions.show(ctx, session_id, entry.tab)
      return result(entry.path, entry.branch, repo.root, session_id, entry.tab)
    end
    local wt, window_id
    wt, window_id, session_id = worktree.reopen(repo, entry, layout_with(vars), opener(ctx, repo.root))
    return result(wt.path, wt.branch, repo.root, session_id, window_id)
  end

  -- The repository of the focused pane, in dir. When that is in none (a
  -- shell cd'ed home), the one the session is named after, found where the
  -- session's other panes are. Fails when that can't be told, and with what
  -- went wrong when dir is in a repository that can't be read.
  local function here_repo(ctx, dir)
    local repo, err = worktree.repo(dir)
    if repo then return repo end
    if not tostring(err):find("not a git repository", 1, true) or not ctx.session_id then host.fail(err) end

    local label = sessions.label_of(ctx.session_id)
    local found, asked, named = {}, { [dir] = true }, {}
    local _, panes = sessions.tabs(ctx.session_id)
    for _, pane in ipairs(label and panes or {}) do
      local cwd = sessions.pane_dir(ctx.session_id, pane.block_id)
      if cwd and not asked[cwd] then
        asked[cwd] = true
        local r = worktree.repo(cwd)
        if r and named[r.root] == nil then
          named[r.root] = sessions.label(r.root) == label
          if named[r.root] then found[#found + 1] = r end
        end
      end
    end
    if #found == 1 then return found[1] end

    local roots = {}
    for i, r in ipairs(found) do roots[i] = r.root end
    if #found > 1 then
      host.fail(dir .. " is in no repository, and this session's panes are in more than one clone of "
        .. label .. " (" .. table.concat(roots, ", ") .. "): cd into the one to use")
    end
    host.fail(dir .. " is in no repository" .. (label and (", nor is any pane of this session in " .. label) or "")
      .. ": cd into the repository first")
  end

  -- A session in a directory that is no repository: a new one, or one to
  -- become one, made first when it is not there and making it may be asked
  -- for. err is why it could not be opened as a repository.
  local function open_dir(ctx, dir, err, may_make)
    if dir:sub(1, 1) ~= "/" then host.fail(err) end
    local state, real = host.look(dir)
    if state == "missing" then
      if not may_make then host.fail(dir .. " is not there") end
      if not picker.ask_make(dir) then return end
      real = host.make_dir(dir)
    elseif state == "inside" then
      host.fail(dir .. " would be in a repository")
    elseif state == "other" then
      host.fail(dir .. " is no directory")
    elseif state ~= "plain" then
      host.fail(err)
    end
    local session_id, label = sessions.open(real)
    sessions.show(ctx, session_id)
    return { session_id = session_id, label = label }
  end

  rex.action{
    name = "workspaces_finish",
    title = "Workspaces: Finish Worktree",
    description = "Close the focused worktree's tab and remove the worktree, if its work is all in Git elsewhere",
    keywords = "git worktree done close remove",
    run = function(ctx)
      -- compat(rex<1.0.2)
      if host.needs_hand_over(ctx) then host.fail("finish it on the session's host") end
      local session_id = ctx.session_id
      local window_id = ctx.block_id and sessions.tab_of(session_id, ctx.block_id)
      if not window_id then host.fail("no tab is focused") end
      local repo, err = worktree.repo(host.pane_dir())
      if repo == nil then host.fail(err) end
      local entry
      for _, e in ipairs(repo.worktrees) do
        if e.tab == window_id then entry = e end
      end
      if not entry then host.fail("this tab is not a worktree's") end
      local why = worktree.finish(repo.root, session_id, window_id, entry.path, sessions.ttys(session_id, window_id))
      if why then host.fail("kept " .. (entry.label or entry.id) .. ": " .. why) end
      sessions.close_tab(session_id, window_id)
      return { path = entry.path, closed = window_id }
    end,
  }

  rex.action{
    name = "workspaces_open_repo",
    title = "Workspaces: Open Repository…",
    description = "Go to a repository's session or a worktree in it, start a new one, or make the session",
    keywords = "git project worktree",
    args = { repo = "string?" },
    run = function(ctx, args)
      -- compat(rex<1.0.2)
      if host.needs_hand_over(ctx) then
        -- The focused pane's directory, for when its repository is the choice
        local ok, dir = pcall(host.pane_dir)
        return host.hand_over(ctx, "open repo", ok and dir or nil,
          "workspaces_open_repo", args.repo and "repo=" .. args.repo)
      end

      local dir = args.repo or picker.ask_repo(ctx, opts)
      if dir == nil then return end

      local repo, err = worktree.repo(dir)
      if repo == nil then return open_dir(ctx, dir, err, args.repo == nil) end
      local open = not args.repo and sessions.find(sessions.label(repo.root))
      if open then
        worktree.watch(repo.root, open)
        local choice = picker.ask_worktree(repo, open)
        if choice == nil then return end
        if type(choice) == "table" and choice.path then return open_worktree(ctx, repo, choice) end
        if type(choice) == "table" then return new_worktree(ctx, repo.root, choice.name) end
      end

      local session_id, label = sessions.open(repo.root)
      sessions.show(ctx, session_id)
      return { session_id = session_id, label = label }
    end,
  }

  rex.action{
    name = "workspaces_repos",
    title = "Workspaces: List Repositories",
    description = "List the repositories the repos option names, each with its session's name and whether it is open",
    keywords = "git project list",
    run = function(ctx)
      if opts.repos == nil then
        host.fail("no repos option: set repos in setup to list the repositories")
      end
      -- compat(rex<1.0.2)
      if host.needs_hand_over(ctx) then host.fail("list them on the session's host") end
      local paths = picker.listed(opts.repos)
      local names, open = sessions.labels(paths), sessions.ids()
      local repos = {}
      for i, path in ipairs(paths) do
        local session_id = open[names[path]]
        repos[i] = { path = path, name = names[path], open = session_id ~= nil, session_id = session_id }
      end
      return { repos = repos }
    end,
  }

  rex.action{
    name = "workspaces_open",
    title = "Workspaces: New Worktree…",
    description = "Make a Git worktree and open a tab for it, its branch starting from base if given; with path, open one that is there",
    keywords = "git worktree",
    -- vars goes to the layout as wt.vars (a first prompt for the agent)
    args = { name = "string?", repo = "string?", path = "string?", base = "string?", vars = "object?" },
    run = function(ctx, args)
      if args.path and args.base then host.fail("base is only for a new worktree, not with path") end
      local dir = args.path or args.repo or host.pane_dir()
      -- compat(rex<1.0.2)
      local away = host.needs_hand_over(ctx)
      -- Passed on as the action was given it, when it is run elsewhere. An
      -- empty one is left out, as it may be encoded as [], which is no object
      local vars = args.vars and next(args.vars) and "vars=" .. rex.json.encode(args.vars)

      if args.path then
        -- compat(rex<1.0.2)
        if away then
          return host.hand_over(ctx, args.path:match("([^/]+)$"), dir, "workspaces_open", "path=" .. args.path, vars)
        end
        local repo, err = worktree.repo(args.path)
        if repo == nil then host.fail(err) end
        for _, e in ipairs(repo.worktrees) do
          if e.path == args.path then return open_worktree(ctx, repo, e, args.vars) end
        end
        host.fail("no worktree of " .. repo.root .. " at " .. args.path)
      end

      -- Can't be asked from here when away: the CLI runs on the session's host
      local repo
      if not away then
        if args.repo then
          local err
          repo, err = worktree.repo(args.repo)
          if repo == nil then host.fail(err) end
        else
          repo = here_repo(ctx, dir)
        end
      end

      local name = args.name
      if name then
        local problem = worktree.name_problem(name)
        if problem then host.fail(problem) end
      else
        name = picker.ask_name(repo and repo.repo or dir:match("([^/]+)/*$") or dir)
        if name == nil then return end
      end

      -- compat(rex<1.0.2)
      if away then
        local given = { "name=" .. name, "repo=" .. dir }
        if args.base then given[#given + 1] = "base=" .. args.base end
        if vars then given[#given + 1] = vars end
        return host.hand_over(ctx, name ~= "" and name or "worktree", dir, "workspaces_open",
          (table.unpack or unpack)(given))
      end

      return new_worktree(ctx, repo.root, name, args.vars, args.base)
    end,
  }
end

return M
