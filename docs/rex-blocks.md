# Notes on Rex blocks

Rex Server 1.1 can run blocks written in Lua. Rex has not documented this API.
These are notes from building [`plan_block.lua`](../contrib/rex/plan_block.lua)
on 1.1.0-preview.2, for anyone who writes a block. A later version can behave
differently.

> **Unofficial.** These notes are not affiliated with or endorsed by
> Superlogical, the makers of Rex.

Start with [BLOCKS.md](https://github.com/tomgeorge/dotfiles/blob/master/rex/BLOCKS.md)
in tomgeorge/dotfiles. It describes the whole API: how to declare a plugin and a block
type, and how to draw. This page has only what we tested ourselves, and one
correction.

## Life of a block

- **`Type:create()` runs for a new block, and again for each open block**
  after a restart of the plugin, a config reload, or a restart of the server.
  Start your timers there. BLOCKS.md says that no such hook exists.
- `self.state` is saved with the block. `self.cache` is empty after a restart.
- An open block keeps the methods it started with. Close it and open it again
  to get new ones.
- For a moment after a restart, a call to the block fails with
  `block_unavailable`. Try the call again.
- A method that doesn't declare `args` gets an empty table.

## Commands hold up the keys

`draw` can't run a command. Run commands from a timer, a key, or a method.

While `rex.exec` runs, the block takes no keys. They wait, and none is lost, but
the block feels slow. So load data once, and filter it in Lua. `plan` reads
15,000 file names in about 0.3 seconds when you type `@`, then filters them in
a few milliseconds for each key.

`rex.exec` has the environment of the Rex server, which can lack the `PATH` of
your shell. To start a program that needs yours, open a split that runs an
interactive shell:

```lua
command = { shell, "-i", "-c", 'exec "$0" "$@"', "nvim", "+120", "--", path }
```

## Typing

`self:input` opens a prompt and returns its text at the end. It doesn't report
the keys on the way. While it is open, the timers and method calls of that block
wait.

To react to each key, draw a prompt of your own:

- Bind every character from `!` to `~`, and `space`. Each one is a key.
- `J` and `shift+j` are the same key. Bind one of them.
- A character outside ASCII, such as `é`, has no key. It arrives only in
  `on.paste`.
- `shift+space` counts as `space`, but `shift+backspace` does not count as
  `backspace`. Bind both.
- Rex ignores the name of a key that it doesn't know. It writes a line with
  `level=WARN` to the server log, so look there.

`plan_block.lua` has such a prompt, in the part named "The prompt".

## Drawing and the mouse

- `rex.text.wrap` drops only the spaces it breaks at, and it cuts a word that is
  too long. So you can wrap the plain text, find each line in it again, and then
  put the styles back.
- `on.mouse` gets a press with its cell, counted from 1. Rex keeps no record of
  what you drew there. Save the place of each link when you draw it.
- `rex.session.new_split` works from a key or a click. `rex.session.view` has
  the layout of the tab, to find the pane beside the block.

## Other panes

- To type into another pane, call `rex.block(id):input` with a `paste` part and
  an `enter` key. Call `program_status` first. If an agent there is `blocked`,
  Enter would answer its question.
- Rex 1.0 and later set `REX_BLOCK` in a pane, not `REX_SESSION`.
  `rex whoami --json` has the session.

## Tests

Run a second server, so that a mistake never touches your own sessions:

```sh
rex server run --listen unix:///tmp/lab/s.sock --state-dir /tmp/lab/state
rex -S unix:///tmp/lab/s.sock --autostart=false new lab
```

- Give it a `HOME` and an `XDG_CONFIG_HOME` of its own.
- Keep the path of the socket short. macOS allows 103 bytes.
- A block that is not on a screen has no size, and draws nothing. Call its
  `resize` method first.
- `rex send-key` presses keys, `rex send` types text, and `rex capture` prints
  the screen. `rex capture --format vt` keeps the styles.
- `rex api call block.event` sends a click or a paste. It counts cells from 0,
  but `on.mouse` counts them from 1.

[`scripts/smoke-block.sh`](../scripts/smoke-block.sh) does all of this. It runs
about 160 checks in 5 seconds.
