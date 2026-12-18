# Antigravity CLI plugin

Install the plugin into `~/.gemini/config/plugins/aimux`, with `aimux` on `PATH`
(or set `AIMUX_BIN` to the executable path) and `jq` installed:

```sh
source_dir="$PWD/integrations/antigravity"
plugin_dir="$HOME/.gemini/config/plugins/aimux"
mkdir -p "$plugin_dir"
ln -s "$source_dir/plugin.json" "$source_dir/hooks.json" "$source_dir/aimux-hook.sh" "$plugin_dir/"
```

Start a new `agy` session inside tmux so Antigravity loads `hooks.json`.

The plugin tracks each conversation ID separately via `aimux session`:

- `SessionStart` registers the session as `idle`.
- `PreInvocation` marks it `working`.
- `PreToolUse` marks it `blocked` for `ask_question`, `run_command` with
  `BypassSandbox: true`, and `edit_file` / `write_file` outside the workspace or
  artifact directory (`jq` is used to inspect the payload; without `jq`, only
  `ask_question` is detected).
- `PostToolUse` returns the session to `working`.
- `Stop` marks the session `done` (or keeps it `working` while background work
  is still active).
