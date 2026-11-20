# OpenCode V2 adapter

Add the absolute path to this directory to the existing `plugins` array in
`~/.config/opencode/cli.json` (or `$XDG_CONFIG_HOME/opencode/cli.json`):

```json
{
  "plugins": ["/absolute/path/to/aimux/integrations/opencode"]
}
```

Use [OpenCode's TUI plugin configuration](https://opencode.ai/docs/cli/plugins),
not the server's `opencode.json`. The adapter runs in the terminal that owns
`TMUX_PANE`, even when the OpenCode server is shared or remote. Keep `aimux` on
that terminal's `PATH`, or set `AIMUX_BIN` to the executable path.

Each pane starts `idle`. The adapter follows the session displayed in that
terminal and its known descendants, and retains a previously displayed family
while it is active. It does not claim tabs synced from other terminals. Explicitly
opening the same session in two panes shares that session's activity. Pending
permissions and forms (including the V2 question tool) take precedence over
execution state. Location-wide forms are ignored because they have no owning
session. The pane becomes `done` when its tracked work settles; aimux handles
acknowledgement. A normal TUI exit or plugin unload clears the row.

Run the adapter logic checks with `node --test integrations/opencode/adapter.test.js`.
