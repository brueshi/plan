-- The plan checklist as a Rex block. Read only for now.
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
local MARK = { todo = "[ ]", in_progress = "[~]", done = "[x]" }

-- Named colors follow the terminal's theme.
local style = rex.tui.style
local bold = style{ bold = true }
local dim = style{ dim = true }
local red = style{ fg = "red" }
local cursor = style{ fg = "blue", bold = true }
local TEXT = {
  todo = { style{}, bold },
  in_progress = { style{ fg = "yellow" }, style{ fg = "yellow", bold = true } },
  done = {
    style{ dim = true, strikethrough = true },
    style{ dim = true, strikethrough = true, bold = true },
  },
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

local function read_plan(self)
  local argv = { rex.settings.bin or "plan", "json" }
  if self.options.plan then argv[3] = self.options.plan end
  local r, err = rex.exec(argv, {
    cwd = self.options.dir,
    timeout = EXEC_TIMEOUT,
    -- plan finds the active plan by session.
    env = { REX_SESSION = rex.block(self.id).session_id },
  })
  if not r then return nil, "cannot run plan: " .. tostring(err) end
  if not r.ok then
    local why = (r.stderr or ""):gsub("%s+$", "")
    return nil, why ~= "" and why or "plan failed"
  end
  return { plan = rex.json.decode(r.stdout) }
end

local function clamp_cursor(self)
  local n = self.state.plan and #self.state.plan.tasks or 0
  self.state.sel = math.max(1, math.min(self.state.sel or 1, n))
end

-- The cursor follows its task when lines move around it.
local function keep_cursor(self, old, new)
  local at = old and old.tasks[self.state.sel or 1]
  if not (at and new) then return end
  local here = new.tasks[self.state.sel]
  if here and here.text == at.text then return end
  for i, task in ipairs(new.tasks) do
    if task.text == at.text then
      self.state.sel = i
      return
    end
  end
end

local function refresh(self)
  local got, err = read_plan(self)
  if not got then
    -- Keep the last plan on screen beside the error.
    self.state.err = err
  else
    keep_cursor(self, self.state.plan, got.plan)
    self.state.plan, self.state.err = got.plan, nil
    clamp_cursor(self)
  end
  local p = self.state.plan
  self:set_title(p and string.format("%s %d/%d", p.title, p.done, p.total) or "plan")
  self:redraw()
end

-- create does not run again when the plugin restarts,
-- so draw also makes sure the timer exists.
local function start_polling(self)
  if self.cache.timer then return end
  self.cache.timer = self:every(POLL_SECONDS, function() refresh(self) end)
end

function Plan:create()
  start_polling(self)
  refresh(self)
end

Plan.methods = {
  current = {
    description = "The plan this block shows: path, progress, and every task"
      .. " with its state (todo, in_progress, done) and depth. selected is"
      .. " the task under the person's cursor. found is false when there is"
      .. " no plan. To change a task, edit the file at path.",
    run = function(self)
      refresh(self)
      if self.state.err then error(self.state.err, 0) end
      local p = self.state.plan
      if not p then return { found = false } end
      local task = p.tasks[self.state.sel]
      return {
        found = true,
        path = p.path,
        section = p.section,
        done = p.done,
        total = p.total,
        tasks = rex.json.array(p.tasks),
        selected = task and task.text,
      }
    end,
  },
}

local function move(n)
  return function(self)
    self.state.sel = (self.state.sel or 1) + n
    clamp_cursor(self)
  end
end

Plan.keys.j, Plan.keys.down = move(1), move(1)
Plan.keys.k, Plan.keys.up = move(-1), move(-1)
Plan.keys.g = move(-math.huge)
Plan.keys["shift+g"] = move(math.huge)

-- One entry per screen line. Long tasks wrap under
-- their text, not under their marker.
local function layout(tasks, sel, width)
  local lines, first, last = {}, 1, 1
  for i, task in ipairs(tasks) do
    local lead = 2 + 2 * task.depth
    local room = math.max(width - lead - 4, 1)
    if i == sel then first = #lines + 1 end
    for n, text in ipairs(rex.text.wrap(task.text, room)) do
      lines[#lines + 1] = {
        task = task, text = text, lead = lead,
        head = n == 1, selected = i == sel,
      }
    end
    if i == sel then last = #lines end
  end
  return lines, first, last
end

local function draw_tasks(self, frame)
  local lines, first, last = layout(self.state.plan.tasks, self.state.sel, frame.width)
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
    frame:print(l.lead + 5, y, TEXT[state][l.selected and 2 or 1](l.text))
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

function Plan:draw(screen)
  start_polling(self)
  local body, foot = screen:cut_bottom(2)
  foot:print(1, 1, dim(string.rep("─", foot.width)))
  if self.state.err then
    local line = self.state.err:match("[^\n]*")
    foot:print(1, 2, red(rex.text.truncate(line, foot.width)))
  else
    foot:row(2):hints{
      { key = "j/k", label = "move" },
      { key = "g/G", label = "top/bottom" },
    }
  end

  local plan = self.state.plan
  if not plan then
    body:print(1, 1, bold("plan"))
    if not self.state.err then
      body:print(3, 3, "No plan for this session yet.")
      body:print(3, 5, dim('Run plan new "Title", or plan use FILE#HEADING.'))
    end
    return
  end
  local head, list = body:cut_top(2)
  draw_header(plan, head)
  if #plan.tasks == 0 then
    list:print(3, 1, dim("No tasks yet."))
  else
    draw_tasks(self, list)
  end
end
