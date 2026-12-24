# plan

A live checklist for [Rex](https://www.superlogical.com/rex/docs/), so you can
watch your coding agent's plan beside the session and edit it with the agent.

> **Unofficial.** This is a community add-on. It is not affiliated with or
> endorsed by Superlogical, the makers of Rex.

```
Release pipeline                                   8/14 ▓▓▓▓▓░░░░░
──────────────────────────────────────────────────────────────────
  [x] Stage 1: Audit the deploy scripts                    2 tasks
  [x] Stage 2: Containerize the API                        3 tasks
  [~] Stage 3: Staging environment                             1/3
    [x] Write the deploy script
▸   [~] Raise the timeout in client.go:42
    [ ] Run the smoke tests
  [ ] Stage 4: Production rollout                              0/2
    [ ] Ship to one region
    [ ] Ship to the rest


─ Notes ──────────────────────────────────────────────────────────
Staging is slower than production. Try 30 seconds first.
──────────────────────────────────────────────────────────────────
o open file · space done · ~ doing · a add · A sub · e edit
```

## Why

Plans made with an agent often live only in the conversation, or in one
section of a long document. `plan` puts the plan next to the agent:

- The agent writes its plan to a markdown checklist and checks off stages
  as it works. You see each change within a second.
- You check off, add, edit, and reorder tasks in the same file, with
  Vim-style keys.
- Tasks link to files, and the links open in your editor.
- One key sends a task to the agent.

It comes in two forms with the same keys:

- **The block** is native to Rex. It needs Rex Server 1.1, which is on the
  preview channel. The screen above shows it.
- **The pane** is a program in a terminal. It works in Rex 1.0 too, and shows
  the tasks without the block's extras.

## Requirements

- [Rex](https://www.superlogical.com/rex/docs/installation). The block needs
  Rex Server 1.1.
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

2. Add it to Rex. Download the two Lua files from the
   [latest release](https://github.com/brueshi/plan/releases/latest) into the
   folder of your `init.lua`:

   ```sh
   cd ~/.config/rex
   curl -fLO https://github.com/brueshi/plan/releases/latest/download/plan.lua
   curl -fLO https://github.com/brueshi/plan/releases/latest/download/plan_block.lua
   ```

   Then add this line to `init.lua`:

   ```lua
   require("plan").setup{ key = "cmd+shift+l", block = true }
   ```

   Choose any free key. Run `rex config reload`. The key toggles the plan on
   the right of the current tab. The action is also in the command palette as
   "Toggle Plan Checklist".

   For the pane, leave out `block = true`. Rex 1.0 ignores it and opens the
   pane.

   To upgrade later, do both steps again, so that the binary and the Lua files
   match. Then run `rex config reload`, and close and reopen the plan.

3. Optional: ask your agent to keep plans in `plan`. Add this to your
   `CLAUDE.md` or `AGENTS.md`:

   ```md
   - In a Rex pane (`REX_BLOCK` is set), write the agreed plan to a
     checklist I can watch: run `plan new "<short title>"`, put one
     `- [ ]` task per stage in the file it prints with steps as indented
     subtasks, mark the current stage `[~]`, and check off each stage as
     it completes.
   ```

   Without this, press `w` on the waiting screen. That sends the
   same request to the agent.

## The block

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
- Tasks can name issues in Linear or another tracker. See [Issues](#issues).

### Editor

Files open in Neovim, in a split below the pane beside the plan. To use
another editor, add `editor` to the setup line:

```lua
require("plan").setup{ key = "cmd+shift+l", block = true, editor = "zed" }
```

It can be `nvim`, `vim`, `hx`, `code`, `cursor`, `zed`, or `xcode`. It can also
be a command, such as `{ "subl", "{file}:{line}" }`. Add `split = true` to a
command that runs in a terminal. If Rex can't find the command, give its full
path.

### Methods for agents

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

### Issues

`plan` never signs in to a tracker. It reads the issues that another program
saved to `linear-issues.json`, beside its
[other files](#how-a-plan-is-found). That program can be a script or a Claude
Code plugin. Without the file, nothing changes.

The name comes from Linear, but any tracker works if its IDs look like
`ABC-12`, as Jira's do. Links have to start with `https://`.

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

`type` is the kind of status, in Linear's words: `triage`, `backlog`,
`unstarted`, `started`, `completed`, `canceled`, or `duplicate`. For another
tracker, use the closest one. The list leaves out the last three. Put the issues in the order that the list should
have, and replace the file in one step.

The status of an issue is as old as the file.

### How the block works

Rex runs `plan_block.lua` as a plugin, in a process of its own. The work is
split in two:

- **The `plan` binary does all the reading and writing.** The block calls
  `plan json` each second, and `plan edit` for each change. Go parses the
  Markdown, finds the files and issues that tasks name, and writes under the
  same lock as the pane. There is one parser, so the block and the pane can't
  disagree about a plan.
- **Lua draws the plan and takes the keys.** It gets text that is already split
  into styles and links. An edit names its task by the text and by which
  duplicate it is, never by line.

An edit by an agent never moves your cursor or folds the stage around it.

The block draws its own prompt. Rex's prompt gives its text only when you press
Enter, so it can't list files while you type.

Rex has not documented its block API.
[Notes on Rex blocks](docs/rex-blocks.md) has what we learned about it, for
anyone who writes a block.

### Limits of the block

- Rex passes a block only the keys for ASCII characters. To put another
  character in a task, such as `é`, paste it.
- `@` searches the git repo where the block was opened. In a folder that
  holds several repos, it searches all of them.
- An open block keeps the methods it started with. After you update
  `plan_block.lua`, close the block and open it again.
- The block shows its progress in its title. It does not report a tab status,
  as the pane does.
- A Rex update can break the block. To check it against your version, run
  `scripts/smoke-block.sh`.

## How a plan is found

The block and the pane follow the Rex session's active plan:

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
| `s` | Send the task to the agent beside the plan |
| `w` | On the waiting screen, ask the agent to write its plan |
| `q` | Quit |

These work only in the block:

| Key | Action |
| --- | --- |
| `tab` | Fold or open the stage |
| `o`, or a click on the link | Open the task's file in your editor, or its issue in the browser |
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
  line, and replaces the file in one step, under a lock. You and an agent can
  edit at the same moment without losing a change.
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
