local S = require("support")

local APP = { client_id = "app", session_id = "here", block_id = "pane" }
local web, fix, shut

-- The repository alice/web with the worktree fix open in w2 and shut with no
-- tab, its session open if asked for, and the plugin set up.
local function start(world, opts)
  web = S.repo("alice/web")
  if world.open then
    world.sessions = { { label = "alice/web", session_id = "web", windows = {
      { window_id = "w1", label = "shell", panes = { { block_id = "b1" } } },
      { window_id = "w2", label = "fix", panes = { { block_id = "b2" }, { block_id = "b3" } } },
    } } }
  end
  S.rex(world)
  fix = S.worktree(web, "fix", "w2")
  shut = S.worktree(web, "shut")
  opts = opts or {}
  opts.repos = { "printf", "%s\\n", web }
  S.setup(opts)
  return world
end
local function pick(world, ...)
  world.answers = { web, ... }
  return world.actions.workspaces_open_repo.run(APP, {})
end
local function labels(world)
  local found = {}
  for i, w in ipairs(world.sessions[1] and world.sessions[1].windows or {}) do found[i] = w.label or w.window_id end
  return found
end
local function last_tab(world)
  local windows = world.sessions[1].windows
  return windows[#windows]
end
local ID = "^%a+%-%a+%-%x%x%x%x$"

test("a repository that is not open gets a session, with a shell in the main checkout", function()
  local world = start{}
  local result = pick(world)
  S.eq(#world.asked, 1)
  S.eq(world.sessions[1].label, "alice/web")
  S.eq(world.sessions[1].windows[1].panes[1].options, { cwd = web })
  S.eq(world.queued, { { world.sessions[1].session_id } })
  S.eq(result, { session_id = world.sessions[1].session_id, label = "alice/web" })
end)

test("an open one: Return goes to its session", function()
  for _, answer in ipairs{ "/", { text = "" } } do
    local world = start{ open = true }
    pick(world, answer)
    S.eq(world.queued, { { "web" } })
    S.eq(labels(world), { "shell", "fix" })
  end
end)

test("an open worktree: its tab is shown", function()
  local world = start{ open = true }
  pick(world, fix)
  S.eq(world.queued, { { "web", "w2" } })
  S.eq(labels(world), { "shell", "fix" })
end)

test("the session already on screen is not asked for again", function()
  local world = start{ open = true }
  world.answers = { web, "/" }
  world.actions.workspaces_open_repo.run({ client_id = "app", session_id = "web" }, {})
  S.eq(world.queued, {})
end)

test("a worktree without a tab: it gets one, and the tab is recorded", function()
  local world = start{ open = true }
  local result = pick(world, shut)
  local tab = last_tab(world)
  S.eq(labels(world), { "shell", "fix", "shut" })
  S.eq(world.queued, { { "web", tab.window_id } })
  S.eq(result, { path = shut, branch = "shut", session = "alice/web", session_id = "web", window_id = tab.window_id,
    panes = { { block_id = tab.panes[1].block_id, label = "agent" }, { block_id = tab.panes[2].block_id, label = "shell" } } })
  local e = S.worktrees(web).shut
  S.eq({ e.tab, e.session, e.instance, e.opening }, { tab.window_id, "web", "instance", false })
end)

-- What the default layout runs: the pane is a shell once Claude Code ends
local AGENT = [[claude "$@"; exec "${SHELL:-/bin/sh}" -l]]

test("a typed name: a worktree is made outside the repository, with an agent beside a shell", function()
  local world = start{ open = true }
  local result = pick(world, { text = "new one" })
  local id = result.path:match("[^/]+$")
  S.eq(id:match(ID), id)
  S.eq(result.path, S.root .. "/alice/web/" .. id)
  S.eq(result.branch, id)
  S.eq(S.sh('git -C "$1" symbolic-ref --short HEAD', result.path), id)
  S.eq(labels(world), { "shell", "fix", "new one" })
  local agent, shell = unpack(last_tab(world).panes)
  S.eq(agent.options, { cwd = result.path, command = { "sh", "-c", AGENT } })
  S.eq(shell.options, { cwd = result.path })
  S.eq(result.panes, { { block_id = agent.block_id, label = "agent" }, { block_id = shell.block_id, label = "shell" } })
  local e = S.worktrees(web)[id]
  S.eq({ e.owned, e.label, e.tab }, { true, "new one", last_tab(world).window_id })
end)

test("opening a worktree starts the session's watcher", function()
  local world = start{ open = true }
  pick(world, { text = "new" })
  S.eq(world.logged, {})
  S.eq(S.exec{ "test", "-e", web .. "/.git/rex-workspaces-watch-web.lock" }.ok, true)
end)

test("finishing a worktree with work in it keeps its tab and says why", function()
  local world = start{ open = true }
  S.sh('touch "$1/draft"', fix)
  world.focused = fix
  S.fails("kept fix: it has uncommitted changes", world.actions.workspaces_finish.run,
    { client_id = "app", session_id = "web", block_id = "b2" })
  S.eq(labels(world), { "shell", "fix" })
end)

test("finishing a tab that is not a worktree's", function()
  local world = start{ open = true }
  world.focused = web
  S.fails("this tab is not a worktree's", world.actions.workspaces_finish.run,
    { client_id = "app", session_id = "web", block_id = "b1" })
end)

test("the same name twice makes two worktrees", function()
  local world = start{ open = true }
  local a = pick(world, { text = "dev" })
  local b = pick(world, { text = "dev" })
  S.eq({ a.path ~= b.path, labels(world) }, { true, { "shell", "fix", "dev", "dev" } })
end)

test("a typed name that can't be used is asked for again", function()
  local world = start{ open = true }
  local long = ("x"):rep(65)
  local result = pick(world, { text = long }, "good")
  S.eq({ world.asked[3].value, world.asked[3].confirm }, { long, "Try again: use at most 64 characters" })
  S.eq(last_tab(world).label, "good")
  S.eq(result.branch:match(ID), result.branch)
end)

test("Esc at any prompt changes nothing", function()
  local world = start{ open = true }
  world.answers = {}
  S.eq(world.actions.workspaces_open_repo.run(APP, {}), nil)
  S.eq(pick(world), nil)
  S.eq(world.actions.workspaces_open.run(APP, { repo = web }), nil)
  S.eq({ labels(world), world.queued }, { { "shell", "fix" }, {} })
end)

test("a typed path, also from the home directory", function()
  local world = start{}
  S.sh('ln -s "$1" "$HOME/web"', web)
  world.answers = { { text = "~/web" } }
  world.actions.workspaces_open_repo.run(APP, {})
  S.eq(world.sessions[1].label, "alice/web")
  world.answers = { { text = "web" } }
  S.fails("type a full path, or set repo_home to open web", world.actions.workspaces_open_repo.run, APP, {})
end)

-- Answers the repository prompt with typed text, and then the rest.
local function typed(world, text, ...)
  world.answers = { { text = text }, ... }
  return world.actions.workspaces_open_repo.run(APP, {})
end
local function is_dir(path) return S.exec{ "test", "-d", path }.ok end

test("a directory that is no repository gets a session all the same", function()
  local world = start{}
  local plain = S.tmp .. "/plain"
  S.sh('mkdir -p "$1"', plain)
  local result = typed(world, plain .. "/")
  S.eq(#world.asked, 1)
  S.eq(world.sessions[1].label, "plain")
  S.eq(world.sessions[1].windows[1].panes[1].options, { cwd = plain })
  S.eq(result, { session_id = world.sessions[1].session_id, label = "plain" })
  -- From a script too
  world.actions.workspaces_open_repo.run({ session_id = "here" }, { repo = plain })
  S.eq(#world.sessions, 1)
end)

test("a full path that is not there is made, when you say so", function()
  local world = start{}
  local new = S.tmp .. "/new/thing"
  S.eq(typed(world, new), nil)
  S.eq({ is_dir(new), world.sessions }, { false, {} })
  typed(world, new, "make")
  S.eq(world.asked[4].items[1].title, new)
  S.eq(is_dir(new), true)
  S.eq(world.sessions[1].label, "thing")
  S.eq(world.sessions[1].windows[1].panes[1].options, { cwd = new })
end)

test("a script names what is there, and nothing is made for it", function()
  local world = start{}
  local new = S.tmp .. "/new/other"
  S.fails(new .. " is not there", world.actions.workspaces_open_repo.run, { session_id = "here" }, { repo = new })
  S.eq({ is_dir(new), world.asked }, { false, {} })
end)

test("nothing is made in a repository, or where a file is", function()
  local world = start{}
  S.fails("would be in a repository", typed, world, web .. "/sub/dir")
  S.sh('touch "$1/file"', S.tmp)
  S.fails("is no directory", typed, world, S.tmp .. "/file")
  S.eq({ is_dir(web .. "/sub"), world.sessions }, { false, {} })
end)

test("with repo_home, a name is made there and owner/name beside it", function()
  local world = start({}, { repo_home = S.tmp .. "/src/me/" })
  typed(world, "gh-aa", "make")
  S.eq({ world.asked[2].title, world.asked[2].items[1].title }, { "New directory", S.tmp .. "/src/me/gh-aa" })
  -- In the home directory, shown from ~
  typed(world, "~/new/place", "make")
  S.eq({ world.asked[4].items[1].title, is_dir(S.home .. "/new/place") }, { "~/new/place", true })
  S.eq(world.sessions[1].label, "me/gh-aa")
  typed(world, "bob/tool", "make")
  S.eq({ is_dir(S.tmp .. "/src/bob/tool"), world.sessions[3].label }, { true, "bob/tool" })
  -- One that is there opens as before
  typed(world, "alice/web")
  S.eq(world.sessions[4].label, "alice/web")
  -- The same again goes to the session it has
  typed(world, "gh-aa")
  S.eq({ #world.sessions, world.queued[#world.queued] }, { 4, { world.sessions[1].session_id } })
  for _, bad in ipairs{ "./x", "../x", "x/", "a//b", "a/b/c", "a/../b" } do
    S.fails("full path: " .. bad, typed, world, bad)
  end
  S.eq(#world.sessions, 4)
end)

test("with repo_home, a repository there without origin goes by owner/repo", function()
  local world = start({}, { repo_home = S.tmp .. "/src/me" })
  S.sh('git -C "$1" remote remove origin', web)
  pick(world)
  S.eq(world.sessions[1].label, "alice/web")
end)

test("a repository without origin goes by its directory", function()
  local world = start{}
  S.sh('git -C "$1" remote remove origin', web)
  pick(world)
  S.eq(world.sessions[1].label, "web")
  local result = world.actions.workspaces_open.run(APP, { name = "x", repo = web })
  S.eq(result.path:match("^(.*)/[^/]+$"), S.root .. "/local/web")
end)

test("the worktree action asks for a name, or makes one up", function()
  local world = start{}
  world.focused = fix
  world.answers = { "" }
  local result = world.actions.workspaces_open.run(APP, {})
  S.eq({ world.asked[1].title, world.asked[1].confirm }, { "Worktree", "Open in alice/web" })
  S.eq(result.branch:match(ID), result.branch)
  S.eq(result.path, S.root .. "/alice/web/" .. result.branch)
  S.eq(last_tab(world).label, result.branch)
  S.eq(world.queued[#world.queued], { world.sessions[1].session_id, last_tab(world).window_id })
end)

test("the worktree action from a pane outside the repository takes the session's", function()
  local world = start{}
  local function session(...)
    local panes = {}
    for i, cwd in ipairs{ ... } do panes[i] = { block_id = "b" .. i, cwd = cwd } end
    world.sessions = { { label = "alice/web", session_id = "here", windows = { { window_id = "w1", panes = panes } } } }
  end
  world.focused = S.home
  session(S.home, fix)
  world.answers = { "" }
  local result = world.actions.workspaces_open.run(APP, {})
  S.eq(world.asked[1].confirm, "Open in alice/web")
  S.eq(result.path, S.root .. "/alice/web/" .. result.branch)
  S.eq(last_tab(world).label, result.branch)

  -- No pane in it, or in two clones of it: which one can't be told
  session(S.home)
  S.fails(S.home .. " is in no repository, nor is any pane of this session in alice/web",
    world.actions.workspaces_open.run, APP, {})
  local other = S.tmp .. "/other/web"
  S.sh('rm -rf "$2" && git clone -q "$1" "$2" && git -C "$2" remote set-url origin git@example.com:alice/web.git', web, other)
  session(S.home, web, other)
  S.fails("more than one clone of alice/web (" .. web .. ", " .. other .. ")", world.actions.workspaces_open.run, APP, {})
  -- A path given is taken as it is
  S.fails("not a git repository", world.actions.workspaces_open.run, APP, { repo = S.home })
end)

test("from a script: no prompt, and what is on screen stays", function()
  local world = start{}
  world.actions.workspaces_open.run({ session_id = "here" }, { name = "agent", repo = web })
  world.actions.workspaces_open_repo.run({ session_id = "here" }, { repo = web })
  S.eq({ world.asked, world.queued, labels(world)[2] }, { {}, {}, "agent" })
  S.fails("use at most 64", world.actions.workspaces_open.run, APP, { name = ("x"):rep(65), repo = web })
end)

test("from `rex do`, a client with no screen: nothing is shown, and the panes are told", function()
  local world = start{ open = true }
  local cli = { client_id = "cli", session_id = "here", block_id = "pane" }
  local result = world.actions.workspaces_open.run(cli, { name = "task", repo = web })
  S.eq(world.queued, {})
  S.eq(result.session_id, "web")
  S.eq(result.window_id, last_tab(world).window_id)
  S.eq(result.panes[1].label, "agent")
  S.eq(result.panes[1].block_id, last_tab(world).panes[1].block_id)
  -- A tab that is open already, too
  result = world.actions.workspaces_open.run(cli, { path = fix })
  S.eq({ world.queued, result.window_id, result.panes },
    { {}, "w2", { { block_id = "b2" }, { block_id = "b3" } } })
  world.actions.workspaces_open_repo.run(cli, { repo = web })
  S.eq(world.queued, {})
end)

test("vars go to the layout, for a new worktree and for one opened again", function()
  local plugin, seen = nil, {}
  local world = start({ open = true }, { layout = function(wt)
    seen[#seen + 1] = wt.vars
    local prompt = wt.vars.prompt
    return plugin.pane(wt, prompt and { "claude", "--", prompt } or "claude", { label = "agent" })
  end })
  plugin = require("rex-workspaces")
  local prompt = "it's \"quoted\"\n$HOME `not run`"
  world.actions.workspaces_open.run(APP, { name = "task", repo = web, vars = { prompt = prompt } })
  S.eq(last_tab(world).panes[1].options.command, { "claude", "--", prompt })
  world.actions.workspaces_open.run(APP, { path = shut, vars = { prompt = "again" } })
  world.actions.workspaces_open.run(APP, { name = "plain", repo = web })
  S.eq(seen, { { prompt = prompt }, { prompt = "again" }, {} })
end)

test("the default layout gives vars.prompt to Claude Code as its first prompt", function()
  local world = start{ open = true }
  local prompt = "it's \"quoted\"\n$HOME `not run`"
  local result = world.actions.workspaces_open.run(APP, { name = "task", repo = web, vars = { prompt = prompt } })
  S.eq(last_tab(world).panes[1].options.command, { "sh", "-c", AGENT, "sh", "--", prompt })
  S.eq(result.panes[1].label, "agent")
  -- No prompt, or an empty one: Claude Code waits for one
  world.actions.workspaces_open.run(APP, { name = "plain", repo = web, vars = { prompt = "" } })
  S.eq(last_tab(world).panes[1].options.command, { "sh", "-c", AGENT })
end)

test("the repositories, each with its session's name and whether it is open", function()
  local world = start{ open = true }
  local mine = S.repo("me/tool")
  S.sh('git -C "$1" remote remove origin', mine)
  local plain = S.tmp .. "/src/plain"
  S.sh('mkdir -p "$1"', plain)
  S.setup{ repos = { "printf", "%s\\n", web, mine, plain }, repo_home = S.tmp .. "/src/me" }
  local cli = { client_id = "cli", session_id = "here", block_id = "pane" }
  S.eq(world.actions.workspaces_repos.run(cli, {}), { repos = {
    { path = web, name = "alice/web", open = true, session_id = "web" },
    { path = mine, name = "me/tool", open = false },
    { path = plain, name = "plain", open = false },
  } })
  S.eq({ world.asked, world.queued }, { {}, {} })
  -- None listed
  S.setup{ repos = { "true" } }
  S.eq(world.actions.workspaces_repos.run(cli, {}), { repos = {} })
end)

test("listing the repositories without the repos option says to set it", function()
  local world = start{}
  S.setup{}
  S.fails("no repos option: set repos in setup", world.actions.workspaces_repos.run, APP, {})
end)

test("a repos command that fails stops the listing with its words", function()
  local world = start{}
  S.setup{ repos = "echo nope >&2; exit 3" }
  S.fails("can't list the repositories: nope", world.actions.workspaces_repos.run, APP, {})
end)

test("a worktree that is there, by its path", function()
  local world = start{ open = true }
  world.actions.workspaces_open.run(APP, { path = shut })
  S.eq(labels(world), { "shell", "fix", "shut" })
  S.eq(world.queued[#world.queued], { "web", last_tab(world).window_id })
  world.actions.workspaces_open.run(APP, { path = fix })
  S.eq(world.queued[#world.queued], { "web", "w2" })
  S.fails("no worktree of", world.actions.workspaces_open.run, APP, { path = web })
end)

test("what a new branch starts from", function()
  local world = start({}, { base = "origin/main" })
  S.sh('git -C "$1" commit -q --allow-empty -m "not pushed"', web)
  local result = world.actions.workspaces_open.run(APP, { name = "clean", repo = web })
  S.eq(S.sh('git -C "$1" log -1 --format=%s', result.path), "first")
  S.eq(S.exec{ "git", "-C", web, "rev-parse", result.branch .. "@{upstream}" }.ok, false)
end)

test("base given to the action: the new branch starts from it, in a worktree of its own", function()
  local world = start{}
  local pr = S.sh([[
    git -C "$1" switch -q -c pr
    git -C "$1" commit -q --allow-empty -m "on pr"
    git -C "$1" push -q origin pr
    git -C "$1" switch -q main
    git -C "$1" branch -q -D pr
    git -C "$1" rev-parse origin/pr
  ]], web)
  local result = world.actions.workspaces_open.run(APP, { name = "review", repo = web, base = "origin/pr" })
  S.eq(S.sh('git -C "$1" rev-parse HEAD', result.path), pr)
  S.eq(result.branch:match(ID), result.branch)
  local e = S.worktrees(web)[result.branch]
  S.eq({ e.owned, e.label, e.tab }, { true, "review", last_tab(world).window_id })
end)

test("base with path is refused", function()
  local world = start{ open = true }
  S.fails("base is only for a new worktree, not with path", world.actions.workspaces_open.run, APP,
    { path = shut, base = "origin/main" })
  S.eq(labels(world), { "shell", "fix" })
end)

test("a layout of one's own, given what it needs to know", function()
  local plugin, seen
  local world = start({ open = true }, { layout = function(wt)
    seen = wt
    return rex.layout.vertical(0.5, plugin.pane(wt, "make watch"), plugin.pane(wt, { "claude", "--continue" }))
  end })
  plugin = require("rex-workspaces")
  local result = world.actions.workspaces_open.run(APP, { name = "fix it", repo = web })
  S.eq(seen, { id = result.branch, name = "fix it", root = web, repo = "alice/web", path = result.path,
    branch = result.branch, reopened = false, vars = {} })
  local watch, agent = unpack(last_tab(world).panes)
  S.eq(watch.options, { cwd = seen.path, command = { "sh", "-c", "make watch" } })
  S.eq(agent.options.command, { "claude", "--continue" })
  world.actions.workspaces_open.run(APP, { path = shut })
  S.eq({ seen.name, seen.reopened }, { "shut", true })
end)

test("a layout that fails leaves nothing behind", function()
  local world = start({}, { layout = function() error("no such layout", 0) end })
  S.fails("no such layout", world.actions.workspaces_open.run, APP, { name = "x", repo = web })
  local ids = {}
  for id in pairs(S.worktrees(web)) do ids[#ids + 1] = id end
  table.sort(ids)
  S.eq({ world.sessions, ids }, { {}, { "fix", "shut" } })
end)

test("a tab that can't be made takes the mark away", function()
  local world = start{ open = true }
  world.no_tabs = true
  S.fails("no tabs today", world.actions.workspaces_open.run, APP, { path = shut })
  S.eq(S.worktrees(web).shut.opening, false)
  S.fails("no tabs today", world.actions.workspaces_open.run, APP, { name = "new", repo = web })
  for _, e in pairs(S.worktrees(web)) do S.eq(e.opening, false) end
end)

test("a bare repository is refused", function()
  local world = start{}
  S.fails("bare repositories are not supported", world.actions.workspaces_open.run, APP,
    { name = "fix", repo = S.tmp .. "/origin/alice/web" })
end)

-- compat(rex<1.0.2)
test("a session elsewhere, on an old server: the action is run there, out of sight", function()
  local away = { client_id = "app", session_id = "here", block_id = "pane", server = "studio" }
  local world = start{}
  world.focused = "/there/web"
  world.answers = { "new" }
  world.actions.workspaces_open_repo.run(away, {})
  world.actions.workspaces_open.run(away, {})
  world.actions.workspaces_open.run(away, { name = "v", repo = "/there/web", vars = { prompt = "go" } })
  world.actions.workspaces_open.run(away, { name = "pr", base = "origin/pr" })
  world.actions.workspaces_open.run(away, { name = "both", repo = "/there/web", base = "origin/pr", vars = { prompt = "go" } })
  local got = {}
  for i, b in ipairs(world.hidden) do
    local c = b.options.command
    got[i] = { b.options.cwd, c[1], unpack(c, 5) }
  end
  S.eq(got, {
    { "/there/web", "sh", "pane", "open repo", "workspaces_open_repo" },
    { "/there/web", "sh", "pane", "new", "workspaces_open", "name=new", "repo=/there/web" },
    { "/there/web", "sh", "pane", "v", "workspaces_open", "name=v", "repo=/there/web", 'vars={"prompt":"go"}' },
    { "/there/web", "sh", "pane", "pr", "workspaces_open", "name=pr", "repo=/there/web", "base=origin/pr" },
    { "/there/web", "sh", "pane", "both", "workspaces_open", "name=both", "repo=/there/web", "base=origin/pr",
      'vars={"prompt":"go"}' },
  })
  S.eq(#world.asked, 1)
end)

-- hand-over.sh, run against a rex that answers `do` with result, or fails
-- with it. Returns the commands it ran after the action.
-- compat(rex<1.0.2): this and the tests of it
local function hand_over(result, code)
  local bin, ran = S.tmp .. "/hand-over", S.tmp .. "/hand-over/ran"
  S.sh('rm -rf "$1" && mkdir -p "$1"', bin)
  S.write(bin .. "/result", result)
  S.write(bin .. "/rex", ([[#!/bin/sh
case $* in
  "block inspect"*) echo '{ "owner": "client:app" }' ;;
  *workspaces_open*) cat %s >&%d; exit %d ;;
  *) printf '%%s\n' "$*" >>%s ;;
esac
]]):format(S.quote(bin .. "/result"), code and 2 or 1, code or 0, S.quote(ran)))
  S.sh('chmod +x "$1/rex"; touch "$1/ran"', bin)
  S.sh('PATH="$1:$PATH" sh "$2" pane label workspaces_open_repo', bin,
    "../lua/rex-workspaces/scripts/hand-over.sh")
  return S.read(ran)
end

test("handed over: the session or the tab it opened is shown in the app", function()
  S.eq(hand_over('{\n  "label": "alice/web",\n  "session_id": "session:1"\n}\n'),
    "-C client:app do session.select session_id=session:1\n")
  S.eq(hand_over('{\n  "panes": [ { "block_id": "block:1" } ],\n  "session": "alice/web",\n'
    .. '  "session_id": "session:1",\n  "window_id": "window:1"\n}\n'),
    "-C client:app do session.select session_id=session:1 window_id=window:1\n")
end)

test("handed over: cancelled, nothing is shown; failed, a tab says why", function()
  S.eq(hand_over("null\n"), "")
  local ran = hand_over("no such repository\n", 1)
  S.eq({ ran:find("window new label", 1, true), ran:find("no such repository", 1, true) ~= nil }, { 1, true })
end)

test("a session elsewhere, on a newer server: commands are run on its host", function()
  local world = start{ open = true }
  local count = 0
  rex.exec = setmetatable({ session = function(argv)
    count = count + 1
    local r = S.exec(argv)
    return { ok = r.ok, output = ((r.stdout .. r.stderr):gsub("\n", "\r\n")) }
  end }, { __call = function() error("run on this machine") end })
  world.answers = { web, shut }
  world.actions.workspaces_open_repo.run({ client_id = "app", session_id = "here", server = "studio" }, {})
  S.eq({ labels(world), world.hidden, count > 0 }, { { "shell", "fix", "shut" }, {}, true })
end)

-- A CLI that answers every call as given, standing in for one of another
-- version on the session's host.
local function cli(name, stderr, code)
  local path = S.tmp .. "/" .. name
  S.write(path, ("#!/bin/sh\nprintf '%%s\\n' %s >&2\nexit %d\n"):format(S.quote(stderr), code))
  S.sh('chmod +x "$1"', path)
  return path
end

test("a CLI from before the protocol: the action stops, asking to install the plugin's version", function()
  local world = start({}, { bin = cli("cli-0.1.0", 'rex-workspaces: unknown command "--protocol"', 2) })
  S.fails("the CLI on the session's host (v0.1.0) is older than this plugin", pick, world)
end)

test("a CLI of an older protocol: the same", function()
  local world = start({}, { bin = cli("cli-old",
    "rex-workspaces: the plugin speaks protocol 1; this CLI (v0.2.0 abc1234) speaks protocol 0", 6) })
  S.fails("the CLI on the session's host (v0.2.0) is older than this plugin", pick, world)
end)

test("a CLI of a newer protocol: the action stops, asking to update the plugin", function()
  local world = start({}, { bin = cli("cli-new",
    "rex-workspaces: the plugin speaks protocol 1; this CLI (v9.0.0 abc1234) speaks protocol 2", 6) })
  S.fails("is newer than this plugin; update the plugin to v9.0.0", pick, world)
end)
