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
PARTS="show draw edit methods agent toggle"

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
  mkdir -p "$CONF" "$T/home" "$T/work"
  trap finish_part EXIT
  cp contrib/rex/plan.lua contrib/rex/plan_block.lua "$CONF/"
  echo "require('plan').setup{ block = true, bin = '$ROOT/plan' }" > "$CONF/init.lua"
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
screen_vt() { rexc capture -s "$S" -b "$1" --format vt; }
current() { rexc block call -s "$S" -b "$1" current; }
press() { rexc send-key -s "$S" -b "$B" "$@"; }
# type_text goes to an open prompt, or presses its characters as keys.
type_text() { rexc send -s "$S" -b "$B" -- "$1"; }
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
  type_text "- odd \"text\" 猫"
  press enter
  file_is "A adds a subtask" $'- [~] A\n  - [ ] - odd "text" 猫\n- [ ] B'
  eventually "the cursor goes to it" "▸   [ ] - odd" screen "$B"
  press e
  eventually "e starts from the text" 'edit ›  - odd "text"' screen "$B"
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

  press q
  gone() { rexc block ls -s "$S" --json | jq --arg b "$B" '[.blocks[] | select(.block_id == $b)] | length'; }
  eventually "q closes the block" 0 gone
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
