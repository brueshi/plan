#!/bin/bash
# Runs the Rex block on throwaway Rex servers and checks what it
# draws and returns. Rex's block API is experimental, so run this
# after each Rex update. Your own Rex server is never touched.
#
#   scripts/smoke-block.sh [PATH_TO_REX]     needs Rex Server 1.1, jq
#
# The parts don't depend on each other. Each has its own server, and
# they run at the same time.
set -euo pipefail
cd "$(dirname "$0")/.."
REX=${1:-rex}
PARTS="show draw fold cursor edit prompt files editor issues methods agent toggle"

# A Unix socket path has a limit of about 100
# bytes, so this can't use the long TMPDIR.
ROOT=$(mktemp -d /tmp/plan-smoke.XXXXXX)
trap 'rm -rf "$ROOT"' EXIT

rexc() {
  env -i PATH="$PATH" HOME="$T/home" LANG=en_US.UTF-8 TERM=xterm-256color SHELL=/bin/sh \
    XDG_CONFIG_HOME="$T/config" XDG_STATE_HOME="$T/state" REX_CONFIG="$CONF/init.lua" \
    "$REX" -S "$SERVER" --autostart=false "$@"
}

# run_part NAME: starts a server, runs part_NAME on it, and stops it.
run_part() {
  T=$ROOT/$1
  SERVER=unix://$T/s.sock
  CONF=$T/config/rex
  mkdir -p "$CONF" "$T/home" "$T/work" "$T/bin"
  PATH=$T/bin:$PATH
  trap finish_part EXIT
  cp contrib/rex/plan.lua contrib/rex/plan_block.lua "$CONF/"
  local editor=""
  if [ "$1" = editor ]; then editor=", editor = { '$T/bin/gui', '{line}', '{file}' }"; fi
  echo "require('plan').setup{ block = true, bin = '$ROOT/plan'$editor }" > "$CONF/init.lua"
  printf -- '- [x] First\n- [~] Second\n  - [ ] Third\n' > "$T/work/PLAN.md"
  rexc server run --listen "$SERVER" --state-dir "$T/server" > "$T/server.log" 2>&1 &
  eventually "the plugin starts" "plugin: plan: running" rexc server status
  S=$(rexc new smoke --json | jq -r .session_id)
  "part_$1"
}
finish_part() {
  local code=$?
  if [ $code -ne 0 ]; then
    grep -E 'plugin=plan.*(WARN|ERROR|failed)' "$T/server.log" | tail -5 || true
  fi
  rexc server stop >/dev/null 2>&1 || true
  wait 2>/dev/null || true
}

# eventually WHAT WANT CMD...: CMD's output comes to contain WANT.
eventually() {
  local what=$1 want=$2 got=""
  shift 2
  for _ in $(seq 1 50); do
    got=$("$@" 2>&1 || true)
    if [[ $got == *"$want"* ]]; then echo "ok    $what"; return; fi
    sleep 0.1
  done
  printf 'FAIL  %s\n  want: %s\n  got:  %s\n' "$what" "$want" "$got"
  exit 1
}

open_block() {
  local id
  id=$(rexc block new -s "$S" com.brueshi.plan.checklist "$1" --json | jq -r '.block_ids[0]')
  rexc block call -s "$S" -b "$id" resize '{"columns":60,"rows":12}' >/dev/null
  echo "$id"
}
# open_plan MARKDOWN: opens a block on a new plan, as $PLAN and $B.
open_plan() {
  PLAN=$T/plan.md
  # shellcheck disable=SC2059 # the plan has \n in it
  printf -- "$1" > "$PLAN"
  B=$(open_block "{\"plan\":\"$PLAN\"}")
}
screen() { rexc capture -s "$S" -b "$1"; }
# screen_joined joins what the prompt wraps.
screen_joined() { screen "$1" | tr -d '\n' | sed 's/       *//g'; }
screen_vt() { rexc capture -s "$S" -b "$1" --format vt; }
current() { rexc block call -s "$S" -b "$1" current; }
press() { rexc send-key -s "$S" -b "$B" "$@"; }
# type_text goes to an open prompt, or presses its characters as keys.
type_text() { rexc send -s "$S" -b "$B" -- "$1"; }
event() { rexc api call block.event "{\"session_id\":\"$S\",\"block_id\":\"$B\",\"event\":$1}" >/dev/null; }
paste() { event "{\"type\":\"paste\",\"payload\":{\"text\":\"$1\"}}"; }
# click COLUMN ROW, counted from 0.
click() { event "{\"type\":\"mouse\",\"payload\":{\"kind\":\"press\",\"button\":\"left\",\"x\":$1,\"y\":$2}}"; }
call() { rexc block call -s "$S" -b "$B" "$@"; }
# file_is WHAT LINES: the plan comes to be exactly LINES.
file_is() { eventually "$1" "<$2>" show_file; }
show_file() { echo "<$(cat "$PLAN")>"; }

part_show() {
  B=$(open_block "{\"dir\":\"$T/work\"}")
  eventually "draws the repo's plan" "▸ [x] First" screen "$B"
  eventually "shows progress" "1/3" screen "$B"
  eventually "current returns the tasks" '"state":"in_progress","text":"Second"' current "$B"

  press j j
  eventually "keys move the cursor" '"selected":"Third"' current "$B"
  printf -- '- [ ] New\n- [x] First\n- [~] Second\n  - [ ] Third\n' > "$T/work/PLAN.md"
  eventually "the screen follows the file" "1/4" screen "$B"
  eventually "the cursor stays on its task" '"selected":"Third"' current "$B"

  printf -- '- [ ] From the session\n' > "$T/work/active.md"
  env XDG_STATE_HOME="$T/state" REX_SESSION="$S" "$ROOT/plan" use "$T/work/active.md" >/dev/null
  eventually "switches to the session's plan" "From the session" screen "$B"
  P=$(open_block "{\"plan\":\"$T/work/PLAN.md\"}")
  eventually "a named plan stays put" "Second" screen "$P"

  rexc api call server.plugin_restart '{"name":"plan"}' >/dev/null
  printf -- '- [x] After the restart\n' > "$T/work/active.md"
  eventually "keeps updating after a restart" "After the restart" screen "$B"

  rm "$T/work/active.md" "$T/work/PLAN.md"
  eventually "says when there is no plan" "No plan for this session" screen "$B"
  eventually "current says so too" '"found":false' current "$B"
  eventually "shows an error" "no such file" screen "$P"
  # Such as the name of a key that it does not know.
  warnings() { echo "<$(grep -c 'level=WARN.*plugin=plan' "$T/server.log")>"; }
  eventually "Rex accepts all of the block" "<0>" warnings
}

part_draw() {
  open_plan '# The `auth` plan\n\nBranch **main**, wrapped\nby hand.\n\n- [ ] Run `go test` and read [the docs](https://a.b/c) for **every single thing** it says\n  one\n\n  two\n\n  three **bold**\n- [ ] Plain\n'
  eventually "the title is the heading" "The auth plan  " screen "$B"
  eventually "it is the block's title too" "The auth plan 0/2" rexc block call -s "$S" -b "$B" title
  eventually "markers are not drawn" "▸ [ ] Run go test and read the docs for every single thing" screen "$B"
  eventually "wrapped text lines up" $'\n      it says' screen "$B"
  eventually "code has a color" $'38;5;6mgo test' screen_vt "$B"
  eventually "links open" 'https://a.b/c' screen_vt "$B"
  eventually "the detail area shows notes" $'─ Notes ─' screen "$B"
  eventually "it says how much is cut off" "… 3 more lines" screen "$B"
  eventually "agents get the notes as written" '"notes":"one\n\ntwo\n\nthree **bold**"' current "$B"
  press j
  eventually "a task without notes shows the plan's intro" $'─ About ' screen "$B"
  eventually "the intro is one paragraph" "Branch main, wrapped by hand." screen "$B"
  rexc block call -s "$S" -b "$B" resize '{"columns":60,"rows":8}' >/dev/null
  lacks() { [[ $(screen "$B") == *"$1"* ]] || echo gone; }
  eventually "a short block has no detail area" gone lacks "About"
}

part_fold() {
  open_plan '- [x] One\n  - [x] A\n  - [x] B\n- [~] Two\n  - [x] C\n  - [ ] D\n- [x] Three is finished and has a name too long to fit on one line\n  - [x] E\n- [ ] Loose\n'
  eventually "a finished stage folds to one line" $'▸ [x] One                                            2 tasks\n  [~] Two' screen "$B"
  eventually "an open stage shows its progress" $'1/2\n    [x] C\n    [ ] D' screen "$B"
  eventually "a long name is cut short" $'too long to…   1 task\n  [ ] Loose' screen "$B"
  press j
  eventually "j skips what is folded" '"selected":"Two"' current "$B"
  press shift+g
  eventually "G goes to the last task" '"selected":"Loose"' current "$B"
  press k tab
  eventually "tab opens a stage" $'on one line\n    [x] E' screen "$B"
  press j
  eventually "the cursor goes in" '"selected":"E"' current "$B"
  press tab
  eventually "tab folds it from inside" '"selected":"Three' current "$B"
  eventually "and it is folded" $'1 task\n  [ ] Loose' screen "$B"
  press shift+a
  eventually "A works on a folded stage" "subtask ›" screen "$B"
  type_text "F"
  press enter
  eventually "and opens it at the new task" '▸   [ ] F' screen "$B"
  press k k k k tab
  eventually "a stage with work left folds by hand" "▸ [~] Two" screen "$B"
  eventually "and still shows its progress" $'1/2\n  [x] Three' screen "$B"
  rexc api call server.plugin_restart '{"name":"plan"}' >/dev/null
  eventually "the block comes back after a restart" '"task":"G"' call add '{"text":"G"}'
  eventually "with its folds" $'1/2\n  [x] Three' screen "$B"
}

# An agent's edits never move the cursor.
part_cursor() {
  open_plan '- [~] One\n  - [x] A\n  - [ ] Run tests\n- [ ] Two\n  - [ ] Run tests\n'
  press j j
  eventually "the cursor is in a stage" '"selected":"Run tests"' current "$B"
  printf -- '- [x] One\n  - [x] A\n  - [x] Run tests\n- [ ] Two\n  - [ ] Run tests\n' > "$PLAN"
  eventually "a stage finished around the cursor stays open" '▸   [x] Run tests' screen "$B"
  press k k
  eventually "also on its own line" $'▸ [x] One                                                2/2\n    [x] A' screen "$B"
  press j j j
  eventually "it folds when the cursor leaves" $'  [x] One                                            2 tasks\n▸ [ ] Two' screen "$B"
  press j
  eventually "the cursor is on a duplicate" $'▸   [ ] Run tests' screen "$B"
  printf -- '- [ ] Zero\n  - [ ] Run tests\n- [ ] One\n  - [x] A\n  - [ ] Run tests\n- [ ] Two\n  - [ ] New\n  - [ ] Run tests\n' > "$PLAN"
  eventually "it stays on the right duplicate" $'    [ ] New\n▸   [ ] Run tests' screen "$B"
  eventually "a stage that gets new work opens" $'1/2\n    [x] A' screen "$B"
  printf -- '- [x] One\n  - [x] A\n- [ ] Two\n  - [ ] Run tests\n' > "$PLAN"
  eventually "a stage finished elsewhere folds" $'1 task\n  [ ] Two' screen "$B"
  printf -- '- [x] One\n  - [x] A\n  - [x] Run tests\n- [ ] Two\n' > "$PLAN"
  eventually "a stage opens for a task that moves into it" $'▸   [x] Run tests\n  [ ] Two' screen "$B"

  open_plan '- [x] Same\n  - [x] A\n- [x] Same\n  - [x] B\n- [ ] End\n'
  eventually "two stages with one name fold" $'1 task\n  [x] Same                                            1 task' screen "$B"
  press j tab
  eventually "the second one opens" $'1/1\n    [x] B' screen "$B"
  printf -- '- [x] Same\n  - [x] B\n- [ ] End\n- [ ] More\n' > "$PLAN"
  eventually "the change is on screen" "[ ] More" screen "$B"
  eventually "it stays open when the first one goes" $'1/1\n    [x] B' screen "$B"
}

part_edit() {
  open_plan '- [ ] A\n- [ ] B\n'
  eventually "opens a plan to edit" "▸ [ ] A" screen "$B"
  press space
  file_is "space checks off" $'- [x] A\n- [ ] B'
  press x
  file_is "and unchecks" $'- [ ] A\n- [ ] B'
  type_text "~"
  file_is "~ marks in progress" $'- [~] A\n- [ ] B'
  press shift+j
  file_is "J moves the task down" $'- [ ] B\n- [~] A'
  eventually "the cursor goes with it" "▸ [~] A" screen "$B"
  press shift+k
  file_is "K moves it up" $'- [~] A\n- [ ] B'
  press shift+a
  eventually "A asks for a subtask" "subtask ›" screen "$B"
  type_text "- odd \"text\" "
  paste "猫"
  press enter
  file_is "A adds a subtask" $'- [~] A\n  - [ ] - odd "text" 猫\n- [ ] B'
  eventually "the cursor goes to it" "▸   [ ] - odd" screen "$B"
  press e
  eventually "e starts from the text" 'edit › - odd "text"' screen "$B"
  type_text "!"
  press enter
  file_is "e changes the text" $'- [~] A\n  - [ ] - odd "text" 猫!\n- [ ] B'
  press a
  eventually "a asks for a task" "add ›" screen "$B"
  press esc
  press g d d
  eventually "dd asks when there are subtasks" "and its subtasks? y/n" screen "$B"
  press n
  eventually "n keeps them" "space done" screen "$B"
  press d j d
  file_is "d, another key, d deletes nothing" $'- [~] A\n  - [ ] - odd "text" 猫!\n- [ ] B'
  press g d d y
  file_is "y deletes them" '- [ ] B'
  printf -- '- [ ] N\n  a note\n- [ ] B\n' > "$PLAN"
  eventually "the block shows a task with a note" "[ ] N" screen "$B"
  press g d d
  eventually "dd asks when there are notes" "and its notes? y/n" screen "$B"
  press n shift+j
  file_is "a note moves with its task" $'- [ ] B\n- [ ] N\n  a note'
  press d d y
  file_is "y deletes the note too" '- [ ] B'

  # The block can close before it answers the key.
  press q 2>/dev/null || true
  gone() { rexc block ls -s "$S" --json | jq --arg b "$B" '[.blocks[] | select(.block_id == $b)] | length'; }
  eventually "q closes the block" 0 gone
}

part_prompt() {
  open_plan '- [ ] A\n'
  eventually "opens a plan to type in" "▸ [ ] A" screen "$B"
  press a
  eventually "the prompt says what keys do" "enter save · esc cancel" screen "$B"
  type_text 'aZ q~j@!#$%^&*()_+-={}[]|:;"<>,.?/x'
  eventually "every key types itself" 'add › aZ q~j@!#$%^&*()_+-={}[]|:;"<>,.?/x' screen "$B"
  press ctrl+u
  type_text "one two three"
  press alt+left alt+backspace
  eventually "words can be deleted" "add › one three" screen "$B"
  press home delete end backspace left left
  type_text "X"
  eventually "the caret moves" "add › ne thXre" screen "$B"
  press ctrl+k ctrl+a
  paste "é 猫\\n\\tpasted "
  eventually "a paste becomes one line" "add › é 猫 pasted ne thX" screen "$B"
  printf -- '- [ ] A\n- [ ] By the agent\n' > "$PLAN"
  eventually "the plan updates while you type" "[ ] By the agent" screen "$B"
  eventually "agents can call the block meanwhile" '"text":"By the agent"' current "$B"
  press enter
  file_is "enter saves" $'- [ ] A\n- [ ] é 猫 pasted ne thX\n- [ ] By the agent'
  press a
  type_text "0123456789012345678901234567890123456789012345678901234567890123456789"
  eventually "a long text wraps" $'901234567890123\n      456789' screen "$B"
  press esc
  eventually "esc cancels" "space done" screen "$B"
  press e
  printf -- '- [ ] Gone\n' > "$PLAN"
  eventually "the task goes while you type" "[ ] Gone" screen "$B"
  type_text "!"
  press enter
  eventually "a failed edit keeps your text" "edit › é 猫 pasted ne thX!" screen "$B"
  eventually "and says why" "not found" screen "$B"
}

# open_beside: opens a block on the repo in work, beside a terminal.
open_beside() {
  mkdir -p "$T/work/internal/view" "$T/work/docs"
  touch "$T/work/internal/view/view.go" "$T/work/internal/view/view_test.go" "$T/work/docs/a view.md"
  git -C "$T/work" init -q
  PLAN=$T/work/PLAN.md
  # shellcheck disable=SC2059 # the plan has \n in it
  printf -- "$1" > "$PLAN"
  B=$(rexc block new -s "$S" com.brueshi.plan.checklist "{\"dir\":\"$T/work\"}" --json | jq -r '.block_ids[0]')
  BESIDE=$(rexc block ls -s "$S" --json | jq -r --arg b "$B" '.blocks[] | select(.block_id != $b) | .block_id')
  rexc move -s "$S" "$B" right "$BESIDE" >/dev/null
  call resize '{"columns":60,"rows":12}' >/dev/null
}

part_files() {
  printf '#!/bin/sh\necho "in: $(pwd)"\necho "nvim got: $*"\nexec cat\n' > "$T/bin/nvim"
  chmod +x "$T/bin/nvim"
  open_beside '- [ ] A\n'
  eventually "opens beside a terminal" "▸ [ ] A" screen "$B"
  press o
  eventually "o needs a link" "This task names no file or issue" screen "$B"

  press a
  type_text "I look at me@view.go @"
  eventually "@ lists files" "─ Files ─" screen "$B"
  type_text "VIEW"
  eventually "typing narrows the list" $'▸ internal/view/view.go\n  internal/view/view_test.go\n  docs/a view.md' screen "$B"
  type_text "_t"
  eventually "and narrows it more" $'─\n▸ internal/view/view_test.go\n─ ↑/↓ choose' screen "$B"
  press backspace backspace
  eventually "and widens it" "docs/a view.md" screen "$B"
  type_text ".go:120"
  eventually "a line is not part of the name" "▸ internal/view/view.go" screen "$B"
  press enter
  eventually "enter inserts the path" "add › I look at me@view.go internal/view/view.go:120" screen_joined "$B"
  file_is "and saves nothing yet" '- [ ] A'
  press enter
  file_is "the plan has plain text" $'- [ ] A\n- [ ] I look at me@view.go internal/view/view.go:120'
  eventually "the block draws the short name" "▸ [ ] I look at me@view.go view.go:120" screen "$B"
  eventually "as a link" '38;5;6mview.go:120' screen_vt "$B"
  eventually "agents get the file" '"line":120,"path":"' current "$B"

  press e
  type_text " @view"
  press down down down up down tab
  eventually "keys choose, and tab inserts" '`docs/a view.md`' screen_joined "$B"
  type_text " @internal/test"
  eventually "folders narrow the list too" "▸ internal/view/view_test.go" screen "$B"
  press esc
  lacks() { [[ $(screen "$B") == *"$1"* ]] || echo gone; }
  eventually "esc closes only the list" gone lacks "─ Files ─"
  press enter
  file_is "and enter saves what is typed" $'- [ ] A\n- [ ] I look at me@view.go internal/view/view.go:120 `docs/a view.md` @internal/test'

  eventually "a task with a file offers o" "o open file" screen "$B"
  editors() { rexc block ls -s "$S" --json | jq -r --arg b "$B" --arg t "$BESIDE" '.blocks[] | select(.block_id != $b and .block_id != $t) | .block_id'; }
  editor() { rexc capture -s "$S" -b "$(editors | tail -1)" --unwrap; }
  click 14 3
  click 27 9
  press o
  eventually "o opens Neovim at the line" "nvim got: +120 -- " editor
  eventually "on the file" "/work/internal/view/view.go" editor
  eventually "in its repo" $'/files/work\nnvim got' editor
  count() { editors | wc -l; }
  eventually "a click off a link opens nothing" 1 count
  splits() {
    rexc api call session.view "{\"session_id\":\"$S\"}" | jq -c --arg t "$BESIDE" \
      '[.. | .split? // empty | select(.before.block_id == $t) | .direction]'
  }
  eventually "below the pane beside the plan" '["vertical"]' splits
}

part_editor() {
  printf '#!/bin/sh\necho "$*" >> "%s/opened"\n' "$T" > "$T/bin/gui"
  chmod +x "$T/bin/gui"
  touch "$T/opened"
  open_beside '- [ ] A\n- [ ] I look at the file internal/view/view.go:120 and stop\n  see `docs/a view.md`\n'
  eventually "opens a plan with links" "[ ] I look at the file view.go:120 and stop" screen "$B"
  opened() { cat "$T/opened"; }
  click 24 3 # either side of the link, then its first column
  click 36 3
  click 25 3
  eventually "a click opens your editor on the file" "/editor/work/internal/view/view.go" opened
  eventually "at its line" "120 /" opened
  once() { wc -l < "$T/opened"; }
  eventually "only a click on the link does" 1 once
  press j
  eventually "notes have links" "see a view.md" screen "$B"
  click 6 9
  eventually "and they open" "/editor/work/docs/a view.md" opened
}

part_issues() {
  # Stands in for the real one, which would open a browser.
  printf '#!/bin/sh\necho "$*" >> "%s/opened"\n' "$T" > "$T/bin/open"
  chmod +x "$T/bin/open"
  touch "$T/opened"
  # The file is in plan's state directory, which Rex passes on.
  mkdir -p "$T/state/plan"
  issue() { printf '{"id":"%s","title":"%s","status":"%s","type":"%s","url":"https://linear.app/a/issue/%s/x"}' "$1" "$2" "$3" "$4" "$1"; }
  printf '{"version":1,"issues":[%s,%s,%s,%s]}' "$(issue ABC-20 'Search the notes' 'In Progress' started)" \
    "$(issue ABC-2 'Write the viewer' Todo unstarted)" "$(issue XYZ-7 'Plan the view' Backlog backlog)" \
    "$(issue ABC-9 'Viewed and shipped' Done completed)" > "$T/state/plan/linear-issues.json"
  open_beside '- [ ] Ship ABC-20 before UTF-8\n- [ ] After ABC-9\n'
  call resize '{"columns":60,"rows":20}' >/dev/null
  eventually "an ID is drawn with its status" "▸ [ ] Ship ABC-20 (In Progress) before UTF-8" screen "$B"
  eventually "also once it is closed" "After ABC-9 (Done)" screen "$B"
  eventually "the status has a color" '38;5;3m (In Progress)' screen_vt "$B"
  eventually "a task with an issue offers o" "o open issue" screen "$B"
  eventually "agents get the issue" '"id":"ABC-20","status":"In Progress"' current "$B"
  opened() { echo "<$(cat "$T/opened")>"; }
  click 20 2 # its status is not a part of the link
  click 11 2
  eventually "a click opens it in Linear" "<https://linear.app/a/issue/ABC-20/x>" opened
  press j o
  eventually "and so does o" $'ABC-20/x\nhttps://linear.app/a/issue/ABC-9/x>' opened
  press k shift+a
  type_text "See @abc-2"
  eventually "an exact ID comes first" $'─ Issues ─' screen "$B"
  eventually "with its title and status" $'▸ ABC-2 Write the viewer (Todo)\n  ABC-20 Search the notes (In Progress)\n─ ↑' screen "$B"
  press backspace backspace backspace backspace backspace
  type_text "view"
  eventually "a word lists files, then issues" $'▸ internal/view/view.go\n  internal/view/view_test.go\n  docs/a view.md\n  ABC-2 Write the viewer (Todo)' screen "$B"
  press down down down down enter
  file_is "a pick inserts the ID" $'- [ ] Ship ABC-20 before UTF-8\n- [ ] After ABC-9'
  press enter
  file_is "and the plan keeps plain text" $'- [ ] Ship ABC-20 before UTF-8\n  - [ ] See XYZ-7\n- [ ] After ABC-9'
  # Another folder, with no repo in it.
  B=$(open_block "{\"plan\":\"$PLAN\",\"dir\":\"$T/home\"}")
  press a
  type_text "@20"
  eventually "issues are listed outside a repo" "▸ ABC-20 Search the notes" screen "$B"
  type_text "x"
  eventually "which says why there are no files" "no git repo" screen "$B"
}

part_methods() {
  open_plan '- [ ] B\n'
  eventually "opens a plan for an agent" "▸ [ ] B" screen "$B"
  eventually "add works for an agent" '"task":"C"' call add '{"text":"C"}'
  eventually "and under a task" '"task":"D"' call add '{"text":"D","under":"c"}'
  eventually "set_state works too" '"state":"in_progress"' call set_state '{"task":"d","state":"in_progress"}'
  file_is "the agent's edits are in the file" $'- [ ] B\n- [ ] C\n  - [~] D'
  eventually "they leave the cursor alone" '"selected":"B"' current "$B"
  eventually "a bad state is refused" "use todo, in_progress, or done" call set_state '{"task":"d","state":"x"}'
}

part_agent() {
  # A pane that says it is Claude Code, and prints what is typed.
  agent() {
    printf '#!/bin/sh\nprintf "\\033]7501;state=%s:app=claude-code\\033\\\\"\nexec cat\n' "$1" > "$T/agent-$1"
    chmod +x "$T/agent-$1"
    rexc run -s "$S" --json -- "$T/agent-$1" | jq -r '.block_ids[0]'
}
open_plan '- [ ] B\n- [ ] C\n'
press s
eventually "s says when there is no agent" "no claude pane" screen "$B"
A=$(agent blocked)
eventually "the agent reports in" '"state":"blocked"' rexc block call -s "$S" -b "$A" program_status
press s
eventually "s refuses a waiting agent" "waiting for an answer" screen "$B"
rexc block close -s "$S" "$A" >/dev/null
A=$(agent idle)
eventually "the agent reports in" '"state":"idle"' rexc block call -s "$S" -b "$A" program_status
press s
eventually "s sends the task" "Sent to claude: B" screen "$B"
eventually "the agent gets it" "plan.md: B" rexc capture -s "$S" -b "$A" --unwrap

B=$(open_block "{\"dir\":\"$T/home\"}")
eventually "a block with no plan offers w" "ask claude for its plan" screen "$B"
press w
eventually "w asks the agent" "Asked claude to write its plan" screen "$B"
eventually "the agent gets that too" "Write the plan we agreed on" rexc capture -s "$S" -b "$A" --unwrap
}

part_toggle() {
  TERM_ID=$(rexc block ls -s "$S" --json | jq -r '.blocks[].block_id' | head -1)
  rexc do plan_pane -s "$S" -b "$TERM_ID" >/dev/null
  labels() { rexc block ls -s "$S" --json | jq -c '[.blocks[] | select(.label == "plan") | .flavor]'; }
  eventually "the action opens the block" '["com.brueshi.plan.checklist"]' labels
  rexc do plan_pane -s "$S" -b "$TERM_ID" >/dev/null
  eventually "the action closes it" '[]' labels
}

go build -o "$ROOT/plan" ./cmd/plan
pids=()
for part in $PARTS; do
  (run_part "$part") > "$ROOT/$part.out" 2>&1 &
  pids+=($!)
done
failed=0 i=0
for part in $PARTS; do
  wait "${pids[$i]}" || failed=1
  echo "== $part"
  cat "$ROOT/$part.out"
  i=$((i + 1))
done
exit $failed
