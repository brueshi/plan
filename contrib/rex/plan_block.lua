-- The plan checklist as a Rex block.
-- Not affiliated with Superlogical.
--
-- Needs Rex Server 1.1. Its block API is experimental and
-- undocumented, so a Rex update can break this file.
--
-- plan.lua loads this when you pass block = true. To load it
-- yourself, add this to init.lua:
--
--   rex.plugin{ name = "plan", module = "plan_block",
--               settings = { bin = "/path/to/plan" } }

local POLL_SECONDS = 1
local EXEC_TIMEOUT = 5
local BAR = 10
local MIN_BAR_WIDTH = 30
local MIN_DETAIL_HEIGHT = 9 -- a shorter block shows only tasks
local MARK = { todo = "[ ]", in_progress = "[~]", done = "[x]" }

-- Named colors follow the terminal's theme.
local style = rex.tui.style
local bold = style{ bold = true }
local dim = style{ dim = true }
local red = style{ fg = "red" }
local green = style{ fg = "green" }
local cursor = style{ fg = "blue", bold = true }
-- How each state changes the text it is drawn in.
local TEXT = {
  todo = {},
  in_progress = { fg = "yellow" },
  done = { dim = true, strikethrough = true },
  note = {},
}
local MARK_STYLE = { todo = style{}, in_progress = style{ fg = "yellow" }, done = dim }

local Plan = rex.block_type{
  name = "com.brueshi.plan.checklist",
  title = "Plan",
  description = "The checklist you and your coding agent share.",
  options = {
    plan = "string?", -- FILE#HEADING; else the session's plan
    dir = "string?",  -- where to look for PLAN.md
  },
}

local function first_line(s)
  return (s:match("[^\n]*"))
end

-- Runs plan and returns what it prints: a plan, or nil for none.
-- The second result is an error.
local function run_plan(self, command, arg)
  local r, err = rex.exec({ rex.settings.bin or "plan", command, arg }, {
    cwd = self.options.dir,
    timeout = EXEC_TIMEOUT,
    -- plan finds the active plan by session.
    env = { REX_SESSION = rex.block(self.id).session_id },
  })
  if not r then return nil, "cannot run plan: " .. tostring(err) end
  if not r.ok then
    local why = (r.stderr or ""):gsub("%s+$", ""):gsub("^plan: ", "")
    return nil, why ~= "" and why or "plan failed"
  end
  return rex.json.decode(r.stdout)
end

local function clamp_cursor(self)
  local n = self.state.plan and #self.state.plan.tasks or 0
  self.state.sel = math.max(1, math.min(self.state.sel or 1, n))
end

-- Names each task by the tasks it is under, its text, and which
-- duplicate it is, so that "Run tests" in two stages stay apart.
local function task_keys(plan)
  local keys, under, seen = {}, { [-1] = "" }, {}
  for i, task in ipairs(plan.tasks) do
    local key = (under[task.depth - 1] or "") .. "\n" .. task.text
    seen[key] = (seen[key] or 0) + 1
    keys[i] = key .. "\n" .. seen[key]
    under[task.depth] = keys[i]
  end
  return keys
end

-- The cursor follows its task when lines move around it.
-- Returns whether the task is still there.
local function keep_cursor(self, old, new)
  local sel = self.state.sel or 1
  local at = old and old.tasks[sel]
  if not (at and new) then return false end
  local want = task_keys(old)[sel]
  for i, key in ipairs(task_keys(new)) do
    if key == want then
      self.state.sel = i
      return true
    end
  end
  -- It went under another task, or that task was
  -- renamed. Take the nearest one with its text.
  local best
  for i, task in ipairs(new.tasks) do
    if task.text == at.text and (not best or math.abs(i - sel) < math.abs(best - sel)) then
      best = i
    end
  end
  self.state.sel = best or sel
  return best ~= nil
end

-- Stages ------------------------------------------------------------------

-- A stage is a top-level task with subtasks. Returns the stages in
-- order, and the stage that each task is in.
local function stages(plan)
  local list, of, seen, s = {}, {}, {}, nil
  for i, task in ipairs(plan.tasks) do
    if task.depth == 0 then
      local nth = (seen[task.text] or 0) + 1
      seen[task.text] = nth
      s = {
        key = nth .. ":" .. task.text, first = i, last = i,
        done = 0, total = 0, finished = task.state == "done",
      }
    elseif s then
      if s.total == 0 then
        list[#list + 1] = s
        of[s.first] = s
      end
      of[i], s.last, s.total = s, i, s.total + 1
      if task.state == "done" then s.done = s.done + 1 else s.finished = false end
    end
  end
  return list, of
end

local function is_folded(self, stage)
  local f = self.state.folds and self.state.folds[stage.key]
  return f ~= nil and f.fold
end

-- The stage that hides task i, if one does.
local function hidden_by(self, of, i)
  local s = of[i]
  return s and i ~= s.first and is_folded(self, s) and s or nil
end

-- A stage folds once it is finished, but never around the cursor: it
-- waits for the cursor to leave. A stage that gets new work opens.
local function update_folds(self)
  local plan, sel, old = self.state.plan, self.state.sel, self.state.folds
  if not plan then return end
  local folds = {}
  for _, s in ipairs(stages(plan)) do
    local f = old and old[s.key] or { finished = false, fold = false }
    if f.finished ~= s.finished then
      f = { finished = s.finished, fold = false, wait = s.finished }
    end
    -- In a plan that just opened, the cursor has not been anywhere yet.
    local from = old and s.first or s.first + 1
    if f.wait and not (from <= sel and sel <= s.last) then
      f.fold, f.wait = true, nil
    end
    folds[s.key] = f
  end
  self.state.folds = folds
end

-- Opens the stage around the cursor if it hides the cursor, or, with
-- was_open, if it is folded at all.
local function reveal_cursor(self, was_open)
  local _, of = stages(self.state.plan)
  local s = of[self.state.sel]
  if s and is_folded(self, s) and (was_open or self.state.sel ~= s.first) then
    self.state.folds[s.key] = { finished = s.finished, fold = false, wait = s.finished }
  end
end

local function show(self, plan)
  local old = self.state.plan
  if not (old and plan and old.path == plan.path and old.section == plan.section) then
    old, self.state.sel, self.state.folds = nil, 1, nil
  end
  -- Stages with one name are told apart by their order. When one goes,
  -- the next takes over its fold, which must not close on the cursor.
  local around = old and select(2, stages(old))[self.state.sel or 1]
  local was_open = old and not (around and is_folded(self, around))
  local kept = keep_cursor(self, old, plan)
  self.state.plan, self.state.err = plan, nil
  clamp_cursor(self)
  update_folds(self)
  if kept then
    reveal_cursor(self, was_open)
  elseif plan then
    -- Its task is gone, so the cursor can go to the stage.
    local _, of = stages(plan)
    local s = hidden_by(self, of, self.state.sel)
    if s then self.state.sel = s.first end
  end
  self:set_title(plan and string.format("%s %d/%d", plan.title, plan.done, plan.total) or "plan")
  self:redraw()
end

local function refresh(self)
  local plan, err = run_plan(self, "json", self.options.plan)
  if err then
    -- Keep the last plan on screen beside the error.
    self.state.err = err
    self:redraw()
    return
  end
  show(self, plan)
end

-- Runs for a new block, and again for every open
-- block when the plugin or the server restarts.
function Plan:create()
  self:every(POLL_SECONDS, function() refresh(self) end)
  refresh(self)
end

-- Editing ----------------------------------------------------------------

-- Names the cursor's task by its text and which duplicate it is, so
-- an edit lands on it even if the file or the plan changes first.
local function cursor_ref(self)
  local p = self.state.plan
  local task = p and p.tasks[self.state.sel]
  if not task then return nil end
  local nth = 0
  for i = 1, self.state.sel - 1 do
    if p.tasks[i].text == task.text then nth = nth + 1 end
  end
  return { path = p.path, section = p.section, task = task.text, nth = nth }
end

-- Applies change to the task ref names. Returns the plan, or nil
-- and an error.
local function edit(self, ref, change)
  local req = {}
  for k, v in pairs(ref) do req[k] = v end
  for k, v in pairs(change) do req[k] = v end
  local plan, err = run_plan(self, "edit", rex.json.encode(req))
  if err then return nil, err end
  show(self, plan)
  return plan
end

-- An edit by the person: the cursor goes to the task it touched.
local function edit_here(self, ref, change)
  local plan, err = edit(self, ref, change)
  if err then
    self.cache.message = red(first_line(err))
  elseif plan.focus then
    self.state.sel = plan.focus + 1
    reveal_cursor(self)
  end
end

-- What else goes when the cursor's task is deleted, if anything.
local function deletes_more(self)
  local tasks, i = self.state.plan.tasks, self.state.sel
  if tasks[i + 1] and tasks[i + 1].depth > tasks[i].depth then return "subtasks" end
  return tasks[i].notes and "notes"
end

-- The agent -------------------------------------------------------------

local AGENT = "claude-code"
-- The same words as writePlanPrompt in internal/view.
local WRITE_PLAN = "Write the plan we agreed on to a checklist I can watch: "
  .. 'run `plan new "<short title>"`, then write one `- [ ]` task per stage into '
  .. "the file it prints, with the steps as indented subtasks. Mark finished "
  .. "stages `[x]` and the current one `[~]`, and keep it updated as you finish each step."

-- An agent in this tab wins, then the latest to report.
local function find_agent(self)
  local session = rex.block(self.id).session_id
  local listed, err = rex.session.list_blocks{ session_id = session }
  if not listed then return nil, tostring(err) end
  local here
  for _, b in ipairs(listed.blocks or {}) do
    if b.block_id == self.id then here = b.window_id end
  end
  local best
  for _, b in ipairs(listed.blocks or {}) do
    if (b.flavor or ""):find("^com%.superlogical%.terminal%.") then
      local status = rex.block(b.block_id):program_status{}
      for _, r in ipairs(status and status.records or {}) do
        local a = {
          block_id = b.block_id, state = r.state,
          near = b.window_id == here, at = r.updated_at or "",
        }
        local better = not best or (a.near and not best.near)
          or (a.near == best.near and a.at > best.at)
        if r.effective_app == AGENT and better then best = a end
      end
    end
  end
  if not best then return nil, "no claude pane in this session" end
  return best
end

local function tell_agent(self, text, notice)
  local agent, err = find_agent(self)
  -- Enter would answer a prompt that is on screen.
  if agent and agent.state == "blocked" then
    agent, err = nil, "claude is waiting for an answer; reply to it first"
  end
  if agent then
    -- A paste cannot carry control characters.
    local ok, why = rex.block(agent.block_id):input{ parts = { { paste = text }, { key = "enter" } } }
    if not ok then err = tostring(why) end
  end
  self.cache.message = err and red(first_line(err)) or green(notice)
end

-- Methods for agents ------------------------------------------------------

-- The plan a method works on, or an error the caller sees.
local function plan_now(self)
  refresh(self)
  if self.state.err then error(self.state.err, 0) end
  return self.state.plan
end

-- An edit by an agent: the person's cursor stays where it is.
local function edit_for_agent(self, change)
  local p = plan_now(self)
  if not p then error('no plan for this session yet: run plan new "Title"', 0) end
  local plan, err = edit(self, { path = p.path, section = p.section }, change)
  if err then error(err, 0) end
  local task = plan.tasks[plan.focus + 1]
  return { task = task.text, state = task.state, done = plan.done, total = plan.total }
end

Plan.methods = {
  current = {
    description = "The plan this block shows: path, progress, and every task"
      .. " with its state (todo, in_progress, done), depth, notes, and the first"
      .. " file it names. selected is"
      .. " the task under the person's cursor. found is false when there is"
      .. " no plan.",
    run = function(self)
      local p = plan_now(self)
      if not p then return { found = false } end
      local tasks = {}
      for i, t in ipairs(p.tasks) do
        -- The parsed text is only for drawing.
        tasks[i] = {
          text = t.text, state = t.state, depth = t.depth, notes = t.notes,
          file = t.file and { path = t.file.path, line = t.file.line },
        }
      end
      local task = tasks[self.state.sel]
      return {
        found = true,
        path = p.path,
        section = p.section,
        title = p.title,
        done = p.done,
        total = p.total,
        tasks = rex.json.array(tasks),
        selected = task and task.text,
      }
    end,
  },
  set_state = {
    description = "Set a task to todo, in_progress, or done. task is its text,"
      .. " or a part of it that matches no other task.",
    args = { task = "string", state = "string" },
    run = function(self, args)
      return edit_for_agent(self, { op = "set", task = args.task, state = args.state })
    end,
  },
  add = {
    description = "Add a task at the end of the plan, or as the last subtask of"
      .. " the task that under names by its text or a part of it.",
    args = { text = "string", under = "string?" },
    run = function(self, args)
      return edit_for_agent(self, {
        op = "add", text = args.text, task = args.under, child = args.under ~= nil,
      })
    end,
  },
}

-- Files -------------------------------------------------------------------

-- The first @name in text from a position on: where it starts and ends,
-- and the name. An @ inside a word, as in an email address, is not one.
local function find_mention(text, from)
  while true do
    local at, stop, name = text:find("@([^%s`]+)", from)
    if not at then return nil end
    name = name:gsub("[%.,;:!%?%)]+$", "")
    if name ~= "" and (at == 1 or text:sub(at - 1, at - 1):find("[%s%(`]")) then
      return at, at + #name, name
    end
    from = stop + 1
  end
end

local ask

-- Opens a list of files for each @name in turn, then hands the text to
-- prompt.done. A name that no file matches stays as it was typed.
local function pick_files(self, prompt, text, from, missing)
  local at, stop, name = find_mention(text, from)
  local found, err
  if at then found, err = run_plan(self, "files", name) end
  if not found then
    prompt.done(text)
    local note = err and red(first_line(err)) or missing and dim("No file matches @" .. missing)
    self.cache.message = self.cache.message or note
    return
  end
  if #found.files == 0 then
    return pick_files(self, prompt, text, stop + 1, missing or name)
  end
  self.cache.pick = {
    name = name, files = found.files, sel = 1, top = 1,
    choose = function(path)
      -- plan finds a path with spaces only between backticks.
      if path:find("%s") then path = "`" .. path .. "`" end
      pick_files(self, prompt, text:sub(1, at - 1) .. path .. text:sub(stop + 1), at + #path, missing)
    end,
    cancel = function() ask(self, prompt, text) end,
  }
end

-- Asks for a task's text. prompt.done gets it, unless it is empty
-- or the same as prompt.was.
function ask(self, prompt, text)
  text = self:input{ title = prompt.title, text = text }
  if text and text ~= "" and text ~= prompt.was then pick_files(self, prompt, text, 1) end
end

-- The keys while the list is open.
local function pick_key(self, name)
  local pick = self.cache.pick
  local step = ({
    j = 1, down = 1, k = -1, up = -1, g = -math.huge, ["shift+g"] = math.huge,
  })[name]
  if step then
    pick.sel = math.max(1, math.min(pick.sel + step, #pick.files))
  elseif name == "enter" then
    self.cache.pick = nil
    pick.choose(pick.files[pick.sel])
  elseif name == "esc" or name == "q" then
    self.cache.pick = nil
    pick.cancel()
  end
end

local SHELL = "com.superlogical.terminal.shell"
local POSIX = { sh = true, bash = true, dash = true, ksh = true, zsh = true }

-- An interactive shell has the PATH that Neovim and its
-- language servers get in any other pane.
local function editor_command(file)
  local command = { "nvim" }
  if file.line then command[2] = string.format("+%d", file.line) end
  command[#command + 1] = "--"
  command[#command + 1] = file.path
  local shell = os.getenv("SHELL") or "/bin/sh"
  if not POSIX[shell:match("[^/]*$")] then return command end
  return { shell, "-i", "-c", 'exec nvim "$@"', unpack(command) }
end

-- What is on the other side of this block's split.
local function neighbor(node, id)
  local s = node.split
  if not s then return nil end
  for _, side in ipairs({ { s.before, s.after }, { s.after, s.before } }) do
    if side[1].block_id == id then
      return side[2].split and side[2].split.split_id or side[2].block_id
    end
  end
  return neighbor(s.before, id) or neighbor(s.after, id)
end

-- Opens the task's file below the panes beside the plan. That keeps
-- the plan's width, and the agent's, so its output does not wrap again.
local function open_file(self)
  local file = self.state.plan.tasks[self.state.sel].file
  if not file then
    self.cache.message = dim("This task names no file. Add one with @ in e or a.")
    return
  end
  local session = rex.block(self.id).session_id
  local view, err = rex.session.view{ session_id = session }
  local beside
  for _, w in ipairs(view and view.windows or {}) do
    for _, layer in ipairs(w.layers or {}) do
      beside = beside or (layer.layout and neighbor(layer.layout, self.id))
    end
  end
  if view then
    _, err = rex.session.new_split{
      session_id = session,
      anchor_id = beside or self.id,
      direction = beside and "vertical" or "horizontal",
      side = "after",
      focus = true,
      layout = rex.layout.block{
        flavor = SHELL,
        options = { cwd = file.dir, command = editor_command(file) },
      },
    }
  end
  if err then self.cache.message = red("cannot open the file: " .. first_line(tostring(err))) end
end

-- Keys --------------------------------------------------------------------

-- Every key first clears the last message, and answers the list of
-- files or the delete question if one is open. fn gets the key before
-- it, for dd.
local function on_key(name, fn)
  Plan.keys[name] = function(self)
    local c = self.cache
    local doomed, before = c.doomed, c.before
    c.doomed, c.before, c.message = nil, nil, nil
    if c.pick then
      pick_key(self, name)
    elseif not doomed then
      fn(self, before)
    elseif name == "y" then
      edit_here(self, doomed, { op = "delete" })
    end
    update_folds(self)
    self:redraw()
  end
end

-- fn gets the task under the cursor, and does not run without one.
local function on_task(name, fn)
  on_key(name, function(self, before)
    local ref = cursor_ref(self)
    if ref then fn(self, ref, before) end
  end)
end

-- Moves by n of the tasks on screen, past the folded ones.
local function move_cursor(name, n)
  on_key(name, function(self)
    local plan = self.state.plan
    if not plan or #plan.tasks == 0 then return end
    local _, of = stages(plan)
    local shown, at = {}, 1
    for i in ipairs(plan.tasks) do
      if not hidden_by(self, of, i) then
        shown[#shown + 1] = i
        if i <= self.state.sel then at = #shown end
      end
    end
    self.state.sel = shown[math.max(1, math.min(at + n, #shown))]
  end)
end

local function toggle_fold(self)
  if not self.state.plan then return end
  -- A block saved by an older version has no folds yet.
  if not self.state.folds then update_folds(self) end
  local _, of = stages(self.state.plan)
  local s = of[self.state.sel]
  if not s then return end
  local fold = not is_folded(self, s)
  self.state.folds[s.key] = { finished = s.finished, fold = fold }
  if fold then self.state.sel = s.first end
end

local function change_key(name, change)
  on_task(name, function(self, ref) edit_here(self, ref, change) end)
end

local function add_key(name, title, child)
  on_key(name, function(self)
    local p = self.state.plan
    if not p then return end
    local ref = cursor_ref(self)
    ask(self, {
      title = ref and title or "add ›",
      done = function(text)
        edit_here(self, ref or { path = p.path, section = p.section },
          { op = "add", text = text, child = ref ~= nil and child })
      end,
    })
  end)
end

local function edit_text(self, ref)
  ask(self, {
    title = "edit ›", was = ref.task,
    done = function(text) edit_here(self, ref, { op = "text", text = text }) end,
  }, ref.task)
end

move_cursor("j", 1)
move_cursor("down", 1)
move_cursor("k", -1)
move_cursor("up", -1)
move_cursor("g", -math.huge)
move_cursor("shift+g", math.huge)
change_key("space", { op = "toggle", state = "done" })
change_key("x", { op = "toggle", state = "done" })
change_key("~", { op = "toggle", state = "in_progress" })
change_key("shift+j", { op = "move", delta = 1 })
change_key("shift+k", { op = "move", delta = -1 })
add_key("a", "add ›", false)
add_key("shift+a", "subtask ›", true)
on_key("tab", toggle_fold)
on_task("e", edit_text)
on_task("enter", edit_text)
on_task("d", function(self, ref, before)
  if before ~= "d" then
    self.cache.before = "d"
  elseif deletes_more(self) then
    self.cache.doomed, self.cache.doomed_more = ref, deletes_more(self)
  else
    edit_here(self, ref, { op = "delete" })
  end
end)
on_task("o", open_file)
on_task("s", function(self, ref)
  local where = ref.path .. (ref.section and "#" .. ref.section or "")
  tell_agent(self, "Work on this task from the plan at " .. where .. ": " .. ref.task,
    "Sent to claude: " .. ref.task)
end)
on_key("w", function(self)
  if self.state.plan then return end
  tell_agent(self, WRITE_PLAN, "Asked claude to write its plan. It appears here once written.")
end)
on_key("q", function(self) self:close() end)
-- These only answer the delete question and the list of files.
for _, name in ipairs({ "y", "n", "esc" }) do on_key(name, function() end) end

-- Styles are made once, by what they combine.
local span_styles = {}
local function span_style(state, selected, span)
  local key = table.concat({
    state, selected and "s" or "", span.bold and "b" or "", span.code and "c" or "", span.link or "",
  }, "|")
  if not span_styles[key] then
    local s = {}
    for k, v in pairs(TEXT[state]) do s[k] = v end
    if selected or span.bold then s.bold = true end
    if span.code then s.fg = "cyan" end
    if span.link then s.underline, s.link = true, span.link end
    span_styles[key] = style(s)
  end
  return span_styles[key]
end

-- Wraps spans to width. Each line is a list of { text, span }.
local function wrap_spans(spans, width)
  local plain, ends = "", { [0] = 0 }
  for i, span in ipairs(spans) do
    plain = plain .. span.text
    ends[i] = #plain
  end
  local lines, at = {}, 1
  for _, text in ipairs(rex.text.wrap(plain, width)) do
    -- wrap drops nothing but the spaces it breaks at.
    local from = plain:find(text, at, true) or at
    local to = from + #text - 1
    local line = {}
    for i, span in ipairs(spans) do
      local a, b = math.max(from, ends[i - 1] + 1), math.min(to, ends[i])
      if a <= b then line[#line + 1] = { plain:sub(a, b), span } end
    end
    lines[#lines + 1], at = line, to + 1
  end
  return lines
end

local function print_spans(frame, x, y, line, state, selected)
  for _, part in ipairs(line) do
    x = frame:print(x, y, span_style(state, selected, part[2])(part[1]))
  end
end

-- A stage's count: its progress, or how much a finished one hides.
local function stage_count(self, stage)
  if stage.finished and is_folded(self, stage) then
    return stage.total .. (stage.total == 1 and " task" or " tasks")
  end
  return stage.done .. "/" .. stage.total
end

-- One entry per screen line. Long tasks wrap under
-- their text, not under their marker.
local function layout(self, width)
  local sel = self.state.sel
  local _, of = stages(self.state.plan)
  local lines, first, last = {}, 1, 1
  for i, task in ipairs(self.state.plan.tasks) do
    if not hidden_by(self, of, i) then
      local stage = of[i] and of[i].first == i and of[i]
      local count = stage and stage_count(self, stage)
      local lead = 2 + 2 * task.depth
      local room = math.max(width - lead - 4 - (count and #count + 2 or 0), 1)
      local spans = task.spans or { { text = task.text } }
      local wrapped = wrap_spans(spans, room)
      if stage and is_folded(self, stage) and #wrapped > 1 then
        wrapped = { wrap_spans(spans, math.max(room - 1, 1))[1] }
        table.insert(wrapped[1], { "…", {} })
      end
      if i == sel then first = #lines + 1 end
      for n, line in ipairs(wrapped) do
        lines[#lines + 1] = {
          task = task, line = line, lead = lead,
          head = n == 1, selected = i == sel, count = n == 1 and count,
        }
      end
      if i == sel then last = #lines end
    end
  end
  return lines, first, last
end

local function draw_tasks(self, frame)
  local lines, first, last = layout(self, frame.width)
  -- Scroll only as far as the cursor's task needs.
  local top = self.cache.top or 1
  if last >= top + frame.height then top = last - frame.height + 1 end
  if first < top then top = first end
  top = math.max(1, math.min(top, #lines - frame.height + 1))
  self.cache.top = top

  for y = 1, math.min(frame.height, #lines - top + 1) do
    local l = lines[top + y - 1]
    local state = MARK[l.task.state] and l.task.state or "todo"
    if l.head then
      if l.selected then frame:print(1, y, cursor("▸")) end
      frame:print(l.lead + 1, y, MARK_STYLE[state](MARK[state]))
    end
    print_spans(frame, l.lead + 5, y, l.line, state, l.selected)
    if l.count then frame:print_right(y, dim(l.count)) end
  end
end

local function draw_pick(pick, frame)
  local n = #pick.files
  frame:print(3, 1, dim(string.format("%d %s for @%s", n, n == 1 and "file" or "files", pick.name)))
  local _, list = frame:cut_top(1)
  if pick.sel >= pick.top + list.height then pick.top = pick.sel - list.height + 1 end
  pick.top = math.min(pick.top, pick.sel)
  for y = 1, math.min(list.height, n - pick.top + 1) do
    local i = pick.top + y - 1
    local path = rex.text.truncate_left(pick.files[i], math.max(frame.width - 2, 1))
    if i == pick.sel then list:print(1, y, cursor("▸")) end
    list:print(3, y, i == pick.sel and bold(path) or path)
  end
end

local function draw_header(plan, frame)
  local filled = plan.total > 0 and math.floor(plan.done * BAR / plan.total) or 0
  local progress = string.format("%d/%d", plan.done, plan.total)
  if frame.width >= MIN_BAR_WIDTH then
    progress = progress .. " " .. string.rep("▓", filled) .. string.rep("░", BAR - filled)
  end
  local room = math.max(frame.width - rex.text.width(progress) - 2, 1)
  frame:print(1, 1, bold(rex.text.truncate(plan.title, room)))
  frame:print_right(1, progress)
  frame:print(1, 2, dim(string.rep("─", frame.width)))
end

-- The cursor's notes, else the paragraph that opens the plan.
-- Returns its label and wrapped lines, at most max of them.
local function detail(self, width, max)
  local plan = self.state.plan
  local task = plan.tasks[self.state.sel]
  local label, source = "Notes", task and task.note_lines
  if not source then label, source = "About", plan.intro end
  if not source then return nil end
  local lines = {}
  for _, spans in ipairs(source) do
    for _, line in ipairs(wrap_spans(spans, width)) do lines[#lines + 1] = line end
  end
  if #lines > max then
    local more = #lines - max + 1
    for i = #lines, max, -1 do lines[i] = nil end
    lines[max] = { { string.format("… %d more lines", more), {} } }
  end
  return label, lines
end

local function draw_detail(frame, label, lines)
  frame:print(1, 1, dim("─ " .. label .. " " .. string.rep("─", frame.width - #label - 3)))
  for y, line in ipairs(lines) do print_spans(frame, 1, y + 1, line, "note", false) end
end

local function draw_footer(self, frame)
  frame:print(1, 1, dim(string.rep("─", frame.width)))
  local line = frame:row(2)
  if self.cache.pick then
    line:hints{
      { key = "enter", label = "insert" }, { key = "j/k", label = "move" },
      { key = "esc", label = "back to the text" },
    }
  elseif self.cache.doomed then
    line:print(1, 1, red('Delete "' .. rex.text.truncate(self.cache.doomed.task,
      math.max(frame.width - 34, 8)) .. '" and its ' .. self.cache.doomed_more .. "? y/n"))
  elseif self.cache.message then
    line:print(1, 1, self.cache.message)
  elseif self.state.err then
    line:print(1, 1, red(first_line(self.state.err)))
  elseif not self.state.plan then
    line:hints{ { key = "w", label = "ask claude for its plan" }, { key = "q", label = "quit" } }
  else
    local hints = {
      { key = "space", label = "done" }, { key = "~", label = "doing" },
      { key = "a", label = "add" }, { key = "A", label = "sub" },
      { key = "e", label = "edit" }, { key = "tab", label = "fold" }, { key = "dd", label = "del" },
      { key = "J/K", label = "move" }, { key = "s", label = "send" },
      { key = "q", label = "quit" },
    }
    local task = self.state.plan.tasks[self.state.sel]
    if task and task.file then table.insert(hints, 1, { key = "o", label = "open file" }) end
    line:hints(hints)
  end
end

function Plan:draw(screen)
  local body, foot = screen:cut_bottom(2)
  draw_footer(self, foot)

  local plan = self.state.plan
  if not plan then
    body:print(1, 1, bold("plan"))
    if not self.state.err then
      body:print(3, 3, "No plan for this session yet.")
      body:print(3, 5, cursor("w"), "  ask claude to write its plan here")
      body:print(3, 7, dim('Or run plan new "Title", or plan use FILE#HEADING.'))
    end
    return
  end
  local head, list = body:cut_top(2)
  draw_header(plan, head)
  if self.cache.pick then return draw_pick(self.cache.pick, list) end
  if screen.height >= MIN_DETAIL_HEIGHT then
    local label, lines = detail(self, screen.width, math.floor(screen.height / 3) - 1)
    if label then
      local below
      list, below = list:cut_bottom(#lines + 1)
      draw_detail(below, label, lines)
    end
  end
  if #plan.tasks == 0 then
    list:print(3, 1, dim("No tasks yet. Press a to add one."))
  else
    draw_tasks(self, list)
  end
end
