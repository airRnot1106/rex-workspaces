local S = require("support")

local function list(...) return { "printf", "%s\\n", ... } end
local function says(state, app, message, pid)
  return { app = app, effective_app = app, state = state, msg = message, owner = pid and { pid = pid } }
end
local function pane(label, ...) return { block_id = "pane-" .. label, label = label, records = { ... } } end
local function tab(window_id, label, ...) return { window_id = window_id, label = label, panes = { ... } } end
local function open_repo(world) return world.actions.workspaces_open_repo.run({ client_id = "app", session_id = "here" }, {}) end

test("repositories: the open ones, then by the last conversation, then as listed, Git only for the open", function()
  local web, notes, api, old = S.repo("alice/web"), S.repo("alice/notes"), S.repo("alice/api"), S.repo("alice/old")
  local world = S.rex{ sessions = { { label = "alice/web", session_id = "web", windows = {
    tab("w1", "shell", pane("shell")),
    tab("w2", "new", pane("a", says("working", "claude-code")), pane("shell")),
    tab("w3", "fix", pane("b", says("blocked", "claude-code", "Which one?"))),
  } } } }
  local fix = S.worktree(web, "fix", "w3")
  S.worktree(web, "new", "w2")
  S.worktree(web, "shut")
  S.sh('git -C "$1" switch -q -c draft; git -C "$1" commit -q --allow-empty -m draft', notes)
  S.talked(old, 5 * 86400)
  S.talked(notes, 3 * 86400)
  S.talked(fix, 300)
  S.setup{ repos = list(api, old, notes, web) }
  open_repo(world)
  S.eq(S.rows(world.asked[1]), {
    "terminal | alice/web | fix (waiting), new (working) | 3 tabs · 5m ago",
    "folder | alice/notes |  | 3d ago", -- not open: Git is not asked
    "folder | alice/old |  | 5d ago",
    "folder | alice/api |  | ",
  })
  S.eq(world.asked[1].items[1].id, web)
  S.forget()
end)

test("an open repository with nothing going on", function()
  local web = S.repo("alice/web")
  local world = S.rex{ sessions = { { label = "alice/web", session_id = "web",
    windows = { tab("w1", "shell", pane("shell")) } } } }
  S.setup{ repos = list(web) }
  open_repo(world)
  S.eq(S.rows(world.asked[1]), { "terminal | alice/web |  | 1 tab" })
end)

-- What the repository's row says with these panes in the main checkout's tab
-- and in the one of the worktree fix.
local function going_on(main, fix)
  local web = S.repo("alice/web")
  local world = S.rex{ sessions = { { label = "alice/web", session_id = "web", windows = {
    { window_id = "w1", label = "shell", panes = main }, { window_id = "w2", label = "fix", panes = fix },
  } } } }
  S.worktree(web, "fix", "w2")
  S.setup{ repos = list(web) }
  open_repo(world)
  return world.asked[1].items[1].subtitle
end

test("agents in the main checkout go by its branch, others than Claude Code by name", function()
  S.eq(going_on({ pane("shell", says("blocked", "codex")) }, { pane("fix") }), "main (codex waiting), fix")
  S.eq(going_on({ pane("shell", says("idle", "claude-code")) }, { pane("fix") }), "main, fix")
  S.eq(going_on({ pane("shell", says("idle", "copilot")) }, { pane("fix") }), "main (copilot), fix")
end)

test("of several agents in a tab, the one that wants a look the most", function()
  S.eq(going_on({ pane("shell") }, { pane("fix", says("working", "claude-code")), pane("side", says("error", "codex")) }),
    "fix (codex error)")
  S.eq(going_on({ pane("a", says("done", "claude-code")), pane("b", says("working", "codex")) }, { pane("fix") }),
    "main (done), fix")
end)

test("a state left by a program that ended, or without a name, doesn't count", function()
  S.eq(going_on({ pane("shell", says("blocked", "codex", nil, 99999999)) }, { pane("fix") }), "fix")
  S.eq(going_on({ pane("shell", says("working"), says("working", "")) }, { pane("fix") }), "fix")
  local alive = S.sh("sleep 60 >/dev/null 2>&1 & echo $!")
  S.eq(going_on({ pane("shell", says("blocked", "codex", nil, tonumber(alive))) }, { pane("fix") }), "main (codex waiting), fix")
  S.sh('kill "$1"', alive)
end)

test("worktrees: the way to the session, the open ones, then by the last conversation", function()
  local web = S.repo("alice/web")
  local world = S.rex{ answers = { web }, sessions = { { label = "alice/web", session_id = "web", windows = {
    tab("w1", "shell", pane("shell", says("working", "codex", "Running tests"))),
    tab("w2", "fixing it", pane("fix", says("blocked", "claude-code", "Which one?"))),
  } } } }
  S.worktree(web, "never")
  local old = S.worktree(web, "old")
  local fix = S.worktree(web, "fix", "w2")
  S.sh([[
    git -C "$2" commit -q --allow-empty -m fix
    git -C "$2" branch -m fix-the-thing
    git -C "$1" worktree add -q -b elsewhere "$1-elsewhere"
    git -C "$1" commit -q --allow-empty -m main
  ]], web, fix)
  S.talked(old, 40 * 86400)
  S.setup{ repos = list(web) }
  open_repo(world)
  S.eq(world.asked[2].title, "web")
  S.eq(S.rows(world.asked[2]), {
    "terminal | Go to the session | Running tests | codex working",
    "branch | fixing it | Which one? | ↑1 ↓1 · waiting",
    "folder | old |  | ↓1 · no tab · 40d ago",
    "folder | never |  | ↓1 · no tab",
    "folder | web-elsewhere | elsewhere | ↓1 · no tab",
  })
  S.forget()
end)

test("a worktree being opened says so", function()
  local web = S.repo("alice/web")
  local world = S.rex{ answers = { web }, sessions = { { label = "alice/web", session_id = "web",
    windows = { tab("w1", "shell", pane("shell")) } } } }
  S.sh('rex-workspaces create -C "$1" --root "$2" --id half --label half >/dev/null', web, S.root)
  S.setup{ repos = list(web) }
  open_repo(world)
  S.eq(S.rows(world.asked[2])[2], "clock | half |  | opening")
end)

test("a worktree kept when its tab was closed says why", function()
  local web = S.repo("alice/web")
  local world = S.rex{ answers = { web }, sessions = { { label = "alice/web", session_id = "web",
    windows = { tab("w1", "shell", pane("shell")) } } } }
  local fix = S.worktree(web, "fix", "gone")
  S.write(fix .. "/new", "")
  S.sh('rex-workspaces reclaim --path "$1" --tab gone >/dev/null', fix)
  S.setup{ repos = list(web) }
  open_repo(world)
  S.eq(S.rows(world.asked[2])[2], "package | fix | kept: it has uncommitted changes | no tab")
end)

test("more places where conversations were held", function()
  local web = S.repo("alice/web")
  S.talked(S.home .. "/elsewhere/web/fix", 7200)
  local world = S.rex()
  S.setup{ repos = list(web), history = function(repo)
    S.eq(repo, { path = web, name = "web" })
    return { "~/elsewhere/" .. repo.name }
  end }
  open_repo(world)
  S.eq(S.rows(world.asked[1]), { "folder | alice/web |  | 2h ago" })
  S.forget()
end)

test("conversations in a repository's worktrees count for it", function()
  local web = S.repo("alice/web")
  S.rex()
  S.talked(S.worktree(web, "fix"), 600)
  local world = S.rex()
  S.setup{ repos = list(web) }
  open_repo(world)
  S.eq(S.rows(world.asked[1]), { "folder | alice/web |  | 10m ago" })
  S.forget()
end)

test("without repos, the focused pane's repository", function()
  local web = S.repo("alice/web")
  S.rex()
  local world = S.rex{ focused = S.worktree(web, "fix") }
  S.setup()
  world.actions.workspaces_open_repo.run({ client_id = "app", block_id = "pane" }, {})
  S.eq(world.asked[1].items[1].id, web)
  world.focused = S.tmp
  world.actions.workspaces_open_repo.run({ client_id = "app", block_id = "pane" }, {})
  S.eq(world.asked[2].items, {})
end)

test("the repository the focused pane is in comes first, from a worktree too", function()
  local web, api, notes = S.repo("alice/web"), S.repo("alice/api"), S.repo("alice/notes")
  local world = S.rex{ sessions = { { label = "alice/web", session_id = "web",
    windows = { tab("w1", "shell", pane("shell")) } } } }
  S.talked(api, 3600)
  local function first(focused)
    world.focused = focused
    world.asked = {}
    world.actions.workspaces_open_repo.run({ client_id = "app", session_id = "here", block_id = "pane" }, {})
    local titles = {}
    for i, item in ipairs(world.asked[1].items) do titles[i] = item.title end
    return table.concat(titles, ", ")
  end
  S.setup{ repos = list(web, api, notes) }
  S.eq(first(notes), "alice/notes, alice/web, alice/api")
  S.eq(first(S.worktree(api, "fix")), "alice/api, alice/web, alice/notes")
  S.eq(first(S.tmp), "alice/web, alice/api, alice/notes") -- outside Git
  S.forget()
end)

test("a pane that can't be read leaves the order alone when there are repos", function()
  local web, api = S.repo("alice/web"), S.repo("alice/api")
  local world = S.rex()
  S.talked(api, 60)
  S.setup{ repos = list(web, api) }
  world.actions.workspaces_open_repo.run({ client_id = "app", block_id = "pane" }, {})
  S.eq(world.asked[1].items[1].title, "alice/api")
  S.forget()
end)

test("repos as a string is for the login shell, and its failure is told", function()
  local web = S.repo("alice/web")
  local world = S.rex()
  S.setup{ repos = "echo " .. web .. " | cat" }
  open_repo(world)
  S.eq(world.asked[1].items[1].title, "alice/web")
  S.setup{ repos = "echo no such thing >&2; exit 3" }
  S.fails("can't list the repositories: no such thing", open_repo, world)
end)
