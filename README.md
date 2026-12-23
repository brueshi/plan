# plan

A live checklist pane for [Rex](https://www.superlogical.com/rex/docs/), so
you can watch your coding agent's plan beside the session and edit it with
the agent.

> **Unofficial.** This is a community add-on. It is not affiliated with or
> endorsed by Superlogical, the makers of Rex.

```
 2026-10-28-release-pipeline.md                     5/8 ▓▓▓▓▓▓░░░░
 ──────────────────────────────────────────────────────────────────
   [x] Stage 1: Audit the current deploy scripts
   [x] Stage 2: Containerize the API
   [x] Stage 3: CI build and test
 ▸ [~] Stage 4: Staging environment
   [ ] Stage 5: Production rollout
   [ ] Stage 6: Remove the old scripts
 ──────────────────────────────────────────────────────────────────
 space done · ~ doing · a add · A sub · e edit · dd del · s send · q quit
```

## Why

Plans made with an agent often live only in the conversation, or in one
section of a long document. `plan` puts the plan in a pane next to the
agent:

- The agent writes its plan to a markdown checklist and checks off stages
  as it works. The pane shows each change within a third of a second.
- You check off, add, edit, and reorder tasks in the same file, with
  Vim-style keys.
- One key sends a task to the agent beside the pane.

## Requirements

- [Rex](https://www.superlogical.com/rex/docs/installation)
- Go 1.26 or later to build. Older Go versions download 1.26 automatically.
- macOS. Linux should work, but nobody has tested it yet.
- Optional: [Claude Code](https://claude.com/claude-code) as the agent.
  The send and ask keys look for panes that report themselves as Claude
  Code through Rex's program status.

## Install

1. Install the binary:

   ```sh
   go install github.com/brueshi/plan/cmd/plan@latest
   ```

2. Add the pane to Rex. Copy [`contrib/rex/plan.lua`](contrib/rex/plan.lua)
   next to your `init.lua` (usually `~/.config/rex/`), then add this line
   to `init.lua`:

   ```lua
   require("plan").setup{ key = "cmd+shift+l" }
   ```

   Choose any free key. Run `rex config reload`. The key toggles the plan
   pane on the right of the current tab. The action is also in the command
   palette as "Toggle Plan Checklist".

3. Optional: ask your agent to keep plans in `plan`. Add this to your
   `CLAUDE.md` or `AGENTS.md`:

   ```md
   - In a Rex pane (`REX_BLOCK` is set), write the agreed plan to a
     checklist I can watch: run `plan new "<short title>"`, put one
     `- [ ]` task per stage in the file it prints with steps as indented
     subtasks, mark the current stage `[~]`, and check off each stage as
     it completes.
   ```

   Without this, press `w` on the pane's waiting screen. That sends the
   same request to the agent.

### Native block (experimental)

Rex Server 1.1, now on the preview channel, can run `plan` as a block of
its own instead of a program in a terminal. It has the same keys as the
pane, and it shows more:

- The title is the plan's top-level heading.
- Bold, `code`, and links are drawn as such.
- A stage, which is a top-level task with subtasks, shows its progress. It
  folds to one line when it is finished, but never around your cursor.
- An area at the bottom shows the selected task's notes. For a task without
  notes, it shows the paragraph that opens the plan.
- Tasks can name files. Type `@` in the add or edit prompt, and the repo's
  files are listed as you type. The plan keeps the path as plain text, such
  as `internal/view/view.go:120`. The block draws it as a short link,
  `view.go:120`. Click it, or press `o`, to open it in your editor.
- Tasks can name Linear issues. See [Linear issues](#linear-issues).

To install it:

1. Copy [`contrib/rex/plan_block.lua`](contrib/rex/plan_block.lua) next to
   `plan.lua`.
2. Add `block = true` to the setup line, then run `rex config reload`:

   ```lua
   require("plan").setup{ key = "cmd+shift+l", block = true }
   ```

Files open in Neovim, in a split below the pane beside the plan. To use
another editor, add `editor` to the setup line:

```lua
require("plan").setup{ key = "cmd+shift+l", block = true, editor = "zed" }
```

It can be `nvim`, `vim`, `hx`, `code`, `cursor`, `zed`, or `xcode`. It can also
be a command, such as `{ "subl", "{file}:{line}" }`. Add `split = true` to a
command that runs in a terminal. If Rex can't find the command, give its full
path.

An agent can call the block's methods. They return JSON, and they never
move your cursor:

```sh
rex block call -b BLOCK current      # every task, and the one you selected
rex block call -b BLOCK set_state '{"task":"Staging","state":"done"}'
rex block call -b BLOCK add '{"text":"Smoke test","under":"Staging"}'
```

`task` and `under` take a task's text, or a part of it that matches no
other task.

Each block can show its own plan, so two agents in one session don't have
to share one:

```sh
rex block new com.brueshi.plan.checklist '{"plan":"/path/to/design.md#rollout"}' --split right
```

#### Linear issues

`plan` never signs in to Linear. It reads the issues that another program
saved to `linear-issues.json`, beside its
[other files](#how-a-plan-is-found). That program can be a script or a Claude
Code plugin. Without the file, nothing changes.

With it, the `@` list also has your open issues, by ID or by title. The plan
keeps the ID, such as `ABC-12`. The block draws the ID with its status, and a
click opens the issue.

```json
{
  "version": 1,
  "issues": [
    {
      "id": "ABC-12",
      "title": "Rotate the signing keys",
      "status": "In Review",
      "type": "started",
      "url": "https://linear.app/acme/issue/ABC-12/rotate-the-signing-keys"
    }
  ]
}
```

`type` is Linear's name for the kind of status: `triage`, `backlog`,
`unstarted`, `started`, `completed`, `canceled`, or `duplicate`. The list
leaves out the last three. Put the issues in the order that the list should
have, and replace the file in one step.

Known limits:

- The status of an issue is as old as the file.
- Rex passes a block only the keys for ASCII characters. To put another
  character in a task, such as `é`, paste it.
- `@` searches the git repo where the block was opened. In a folder that
  holds several repos, it searches all of them.
- An open block keeps the methods it started with. After you update
  `plan_block.lua`, close the block and open it again.
- The block shows its progress in its title. It does not report a tab status,
  as the pane does.
- Rex has not documented its block API, so an update can break the block. To
  check it against your version, run `scripts/smoke-block.sh`.

Rex 1.0 ignores `block = true` and opens the pane.

## How a plan is found

The pane follows the Rex session's active plan:

1. The plan an agent made active with `plan new` or `plan use`.
2. Otherwise, `PLAN.md` at the root of the repo.
3. Otherwise, a waiting screen. It switches to the plan when one appears.

```sh
plan                              # follow the session's active plan
plan docs/design.md               # show every task in a file
plan docs/design.md#rollout       # show the tasks under one heading
plan use docs/design.md#rollout   # make it the session's active plan
plan new "Auth refactor"          # start a scratch plan and make it active
plan which                        # print the plan that plan would show
plan json                         # print that plan and its tasks as JSON
```

A heading matches by its text or by its GitHub anchor. Scratch plans and
active-plan pointers are stored in `$XDG_STATE_HOME/plan`, or
`~/.local/state/plan`.

## Keys

| Key | Action |
| --- | --- |
| `j` / `k`, arrows | Move |
| `gg` / `G` | Top / bottom |
| `space` or `x` | Toggle done |
| `~` | Toggle in progress |
| `a` / `A` | Add a task below / add a subtask |
| `e` or `enter` | Edit |
| `dd` | Delete. Asks first when the task has subtasks or notes |
| `J` / `K` | Move the task down / up |
| `s` | Send the task to the agent beside the pane |
| `w` | On the waiting screen, ask the agent to write its plan |
| `q` | Quit |

These work only in the native block:

| Key | Action |
| --- | --- |
| `tab` | Fold or open the stage |
| `o`, or a click on the link | Open the task's file in your editor, or its issue in Linear |
| `@` in a prompt | List files and issues. Up and down choose, `enter` or `tab` inserts |

## Format

Plans are GitHub task lists, plus `[~]` for work in progress:

```md
- [ ] To do
- [~] In progress
- [x] Done
  - [ ] Indented tasks are subtasks
  Other indented lines are the task's notes
```

A plan can be a whole file or one section of a larger document. `plan`
rewrites only task lines and keeps every other byte, line endings
included. A task's notes move with it, and are deleted with it. Task-like
lines in fenced code blocks are ignored.

## How it works with an agent

- **Safe concurrent edits.** Every edit reads the file again, changes one
  line, and replaces the file in one step, under a lock. The pane and an
  agent can edit at the same moment without losing a change.
- **Tasks are matched by text,** not by line number. A task added above the
  cursor does not shift a toggle onto the wrong task.
- **Tab status.** The pane reports its progress to Rex. It reports idle
  with a count while tasks remain, so the tab spinner still means "an agent
  is working". It reports done when the last task is checked.
- **Send guard.** `s` and `w` type into the agent's pane and press Enter.
  They refuse when the agent waits on a prompt, where Enter would answer
  the prompt.

## Limits

- The active plan belongs to the Rex session, not to one tab. With several
  agents in one session, the last `plan new` or `plan use` wins.
- Send and ask look only for Claude Code panes.
- Unix only. File locking uses `flock`. Tested on macOS.

## Development

```sh
go test -race ./...
scripts/smoke-block.sh    # the block, on throwaway Rex servers
```

## License

[MIT](LICENSE)
