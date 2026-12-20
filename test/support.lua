-- A stand-in for Rex, and helpers to set up repositories. Commands the plugin
-- runs are really run.
local S = {}

S.tmp = assert(os.getenv("TMP"))
S.home = assert(os.getenv("HOME"))
-- Where the plugin puts worktrees by default, on this machine.
S.root = S.home .. "/.rex/worktrees"

local function quote(s) return "'" .. tostring(s):gsub("'", [['\'']]) .. "'" end
S.quote = quote

local function read(path)
  local f = io.open(path)
  if not f then return nil end
  local text = f:read("*a")
  f:close()
  return text
end
S.read = read

function S.write(path, text)
  os.execute("mkdir -p " .. quote(path:match("^(.*)/")))
  local f = assert(io.open(path, "w"))
  f:write(text)
  f:close()
end

-- Runs a command as rex.exec does.
function S.exec(argv)
  local words = {}
  for i, a in ipairs(argv) do
    assert(type(a) == "string", "argument " .. i .. " is no string")
    words[i] = quote(a)
  end
  local out, err = S.tmp .. "/stdout", S.tmp .. "/stderr"
  local p = io.popen(table.concat(words, " ") .. " >" .. out .. " 2>" .. err .. " </dev/null; echo $?")
  local code = tonumber(p:read("*a"))
  p:close()
  return { ok = code == 0, code = code, stdout = read(out), stderr = read(err) }
end

-- Runs a script for the test itself, which has to succeed. Returns its output.
function S.sh(script, ...)
  local r = S.exec{ "sh", "-euc", script, "sh", ... }
  if not r.ok then error("failed: " .. script .. "\n" .. r.stderr, 2) end
  return (r.stdout:gsub("%s+$", ""))
end

-- A repository owner/name with one commit on main, pushed to its origin.
function S.repo(label)
  local path = S.tmp .. "/src/" .. label
  S.sh([[
    # A watcher the last test started may still be writing its log there
    for _ in 1 2 3 4 5 6 7 8 9 10; do rm -rf "$1" "$3" "$4" 2>/dev/null && break; sleep 0.2; done
    git init -q --bare -b main "$3"
    git init -q -b main "$1"
    cd "$1"
    git remote add origin "git@example.com:$2.git"
    git config "url.$3.insteadOf" "git@example.com:$2.git"
    git commit -q --allow-empty -m first
    git push -q origin main
    git remote set-head origin main
  ]], path, label, S.tmp .. "/origin/" .. label, S.root .. "/" .. label)
  return path
end

-- A transcript of Claude Code whose last message was some seconds ago.
function S.talked(dir, seconds)
  S.write(S.home .. "/.claude/projects/" .. dir:gsub("[^A-Za-z0-9]", "-") .. "/a.jsonl",
    ('{"cwd":"%s","type":"user","timestamp":"%s"}\n'):format(dir, os.date("!%Y-%m-%dT%H:%M:%S.000Z", os.time() - seconds)))
end

-- A worktree of root made by the CLI as the plugin makes one, named id, and
-- open in the tab window_id, or with no tab. Returns its path.
function S.worktree(root, id, window_id)
  local made = json.decode(S.sh('rex-workspaces create -C "$1" --root "$2" --id "$3" --label "$3"', root, S.root, id))
  if window_id then
    S.sh('rex-workspaces done --path "$1" --op "$2" --tab "$3" >/dev/null', made.path, made.op, window_id)
  else
    S.sh('rex-workspaces cancel --path "$1" --op "$2" >/dev/null', made.path, made.op)
  end
  return made.path
end

-- What the CLI knows of a repository's worktrees, by ID.
function S.worktrees(root)
  local found = {}
  for _, e in ipairs(json.decode(S.sh('rex-workspaces list -C "$1"', root)).worktrees) do found[e.id] = e end
  return found
end

function S.forget() S.sh('rm -rf "$HOME/.claude" "$HOME/.codex" "$HOME/.copilot" "$HOME/.cache/rex-workspaces"') end

-- Compares two values, tables by what is in them.
local function show(v, indent)
  if type(v) ~= "table" then return type(v) == "string" and ("%q"):format(v) or tostring(v) end
  local keys, lines = {}, {}
  for k in pairs(v) do keys[#keys + 1] = k end
  table.sort(keys, function(a, b) return tostring(a) < tostring(b) end)
  indent = indent or ""
  for _, k in ipairs(keys) do
    lines[#lines + 1] = indent .. "  " .. tostring(k) .. " = " .. show(v[k], indent .. "  ")
  end
  return "{\n" .. table.concat(lines, "\n") .. "\n" .. indent .. "}"
end
function S.eq(got, want, what)
  local g, w = show(got), show(want)
  if g ~= w then error((what and what .. ": " or "") .. "got " .. g .. "\nwant " .. w, 2) end
end

function S.fails(want, run, ...)
  local ok, err = pcall(run, ...)
  if ok then error("did not fail", 2) end
  if not tostring(err):find(want, 1, true) then error("failed with: " .. tostring(err), 2) end
end

local ICONS = {}
for name in ("document folder branch terminal code server database package globe link person tag clock star gear plus"):gmatch("%S+") do
  ICONS[name] = true
end

-- A JSON decoder standing in for rex.json, enough for what the CLI prints,
-- and an encoder enough for flat objects of strings.
json = {}
function json.encode(t)
  local keys, parts = {}, {}
  for k in pairs(t) do keys[#keys + 1] = k end
  table.sort(keys)
  for i, k in ipairs(keys) do parts[i] = ("%q:%q"):format(k, t[k]):gsub("\\\n", "\\n") end
  return "{" .. table.concat(parts, ",") .. "}"
end
function json.decode(text)
  local pos = 1
  local function space() pos = text:find("[^ \t\r\n]", pos) or #text + 1 end
  local value
  local ESCAPES = { b = "\b", f = "\f", n = "\n", r = "\r", t = "\t" }
  local function str()
    local out = {}
    pos = pos + 1
    while true do
      local c = text:sub(pos, pos)
      if c == '"' then pos = pos + 1 return table.concat(out) end
      if c == "\\" then
        local e = text:sub(pos + 1, pos + 1)
        if e == "u" then
          local code = tonumber(text:sub(pos + 2, pos + 5), 16)
          out[#out + 1] = code < 128 and string.char(code) or "?"
          pos = pos + 6
        else
          out[#out + 1] = ESCAPES[e] or e
          pos = pos + 2
        end
      else
        assert(c ~= "", "unterminated string")
        out[#out + 1] = c
        pos = pos + 1
      end
    end
  end
  function value()
    space()
    local c = text:sub(pos, pos)
    if c == "{" or c == "[" then
      local t, close = {}, c == "{" and "}" or "]"
      pos = pos + 1
      space()
      if text:sub(pos, pos) == close then pos = pos + 1 return t end
      while true do
        if close == "}" then
          space()
          local k = str()
          space()
          assert(text:sub(pos, pos) == ":", "no colon at " .. pos)
          pos = pos + 1
          t[k] = value()
        else
          t[#t + 1] = value()
        end
        space()
        local sep = text:sub(pos, pos)
        pos = pos + 1
        if sep == close then return t end
        assert(sep == ",", "bad separator at " .. pos)
      end
    end
    if c == '"' then return str() end
    for word, v in pairs{ ["true"] = true, ["false"] = false, ["null"] = "null" } do
      if text:sub(pos, pos + #word - 1) == word then
        pos = pos + #word
        if v == "null" then return nil end
        return v
      end
    end
    local num = text:match("^-?[%d.eE+-]+", pos)
    assert(num, "bad JSON at " .. pos)
    pos = pos + #num
    return tonumber(num)
  end
  return value()
end

-- Sets up the rex global. Returns what the test looks at and changes:
--   sessions  { label, session_id, windows = { { window_id, panes = { { block_id, label, records } } } } }
--   answers   what is answered to rex.ui, in order; none left cancels
--   asked     the options of each prompt
--   queued    what was sent to the app
--   hidden    the blocks made outside any tab
--   focused   the directory of the focused pane; a session's pane is in its cwd
function S.rex(world)
  world = world or {}
  world.sessions = world.sessions or {}
  for _, key in ipairs{ "answers", "asked", "queued", "hidden", "actions", "logged" } do world[key] = world[key] or {} end
  local attached, ids = { here = true }, 0
  local function new_id(prefix) ids = ids + 1 return prefix .. ids end

  local function session(id)
    for _, s in ipairs(world.sessions) do
      if s.session_id == id then return s end
    end
  end
  -- The panes of a layout, as a window has them
  local function panes_of(layout, found)
    found = found or {}
    if layout.block then
      found[#found + 1] = { block_id = new_id("block"), label = layout.block.label or "shell",
        options = layout.block.options }
    else
      for _, part in ipairs(layout.parts) do panes_of(part, found) end
    end
    return found
  end
  local function split(_, ...) return { parts = { ... } } end
  local function ask(o)
    world.asked[#world.asked + 1] = o
    local answer = table.remove(world.answers, 1)
    if answer == nil then return nil, "cancelled" end
    return answer
  end

  rex = {
    exec = setmetatable({}, { __call = function(_, argv) return S.exec(argv) end }),
    action = function(a) world.actions[a.name] = a end,
    log = function(message) world.logged[#world.logged + 1] = message end,
    layout = {
      block = function(b)
        assert(b.flavor == "com.superlogical.terminal.shell")
        return { block = b }
      end,
      horizontal = split,
      vertical = split,
    },
    json = json,
    call = function(method, args)
      if method == "session.list" then return { sessions = world.sessions } end
      if method == "server.status" then return { instance_id = "instance" } end
      if method == "session.attach" then attached[args.session_id] = true return {} end
      -- The app is "app"; any other client is `rex do`'s own
      if method == "client.inspect" then
        return { client = { client_id = args.client_id, info = { kind = args.client_id == "app" and "app" or "cli" } } }
      end
      assert(method == "session.create", method)
      local s = { label = args.label, session_id = new_id("session"), windows = {} }
      for i, w in ipairs(args.initial_windows) do
        s.windows[i] = { window_id = new_id("window"), panes = panes_of(w.layout) }
      end
      world.sessions[#world.sessions + 1] = s
      return { session_id = s.session_id }
    end,
    client = { queue = function(method, args)
      assert(method == "session.select")
      world.queued[#world.queued + 1] = { args.session_id, args.window_id }
    end },
    session = {
      view = function(args)
        if not attached[args.session_id] then return nil, "session is not attached" end
        local windows = {}
        for i, w in ipairs(session(args.session_id).windows) do
          windows[i] = { window_id = w.window_id, label = w.label, layers = { { blocks = w.panes } } }
        end
        return { windows = windows }
      end,
      new_window = function(args)
        if not attached[args.session_id] then return nil, "session is not attached" end
        if world.no_tabs then return nil, "no tabs today" end
        local w = { window_id = new_id("window"), label = args.window_label, panes = panes_of(args.layout) }
        table.insert(session(args.session_id).windows, w)
        return { window_id = w.window_id }
      end,
      new_block = function(args)
        world.hidden[#world.hidden + 1] = args
        return { block_id = new_id("block") }
      end,
    },
    block = { call = function(flavor, method, args)
      assert(flavor == "com.superlogical.terminal")
      if method == "process" then
        -- A pane of a session is where its cwd says; the focused one, the rest
        local s = args.session_id and session(args.session_id)
        for _, w in ipairs(s and s.windows or {}) do
          for _, p in ipairs(w.panes) do
            if p.block_id == args.block_id then return p.cwd and { foreground = { cwd = p.cwd } } end
          end
        end
        return { foreground = { cwd = world.focused } }
      end
      assert(method == "program_status", method)
      for _, w in ipairs(session(args.session_id).windows) do
        for _, p in ipairs(w.panes) do
          if p.block_id == args.block_id then return { records = p.records or {} } end
        end
      end
      return nil, "block not found"
    end },
    ui = {
      input = ask,
      -- Rex refuses a picker whose rows are not right
      pick = function(o)
        local seen = {}
        for i, item in ipairs(o.items) do
          assert(type(item.id) == "string" and item.id ~= "" and not seen[item.id], "items[" .. i .. "]: bad id")
          assert(type(item.title) == "string" and item.title ~= "", "items[" .. i .. "]: bad title")
          assert(item.icon == nil or ICONS[item.icon], "items[" .. i .. "]: bad icon")
          seen[item.id] = true
        end
        return ask(o)
      end,
    },
  }
  return world
end

-- The plugin, loaded anew, with its actions in world.actions.
function S.setup(opts)
  for name in pairs(package.loaded) do
    if name:find("^rex%-workspaces") then package.loaded[name] = nil end
  end
  local plugin = require("rex-workspaces")
  plugin.setup(opts)
  return plugin
end

-- A prompt's rows, one line each: icon, title, subtitle, detail.
function S.rows(prompt)
  local lines = {}
  for i, item in ipairs(prompt.items) do
    lines[i] = table.concat({ item.icon or "", item.title, item.subtitle or "", item.detail or "" }, " | ")
  end
  return lines
end

return S
