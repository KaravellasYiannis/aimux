# Antigravity CLI plugin

Install the plugin into `~/.gemini/config/plugins/aimux`, with `aimux` on `PATH`
(or set `AIMUX_BIN` to the executable path):

```sh
source_dir="$PWD/integrations/antigravity"
plugin_dir="$HOME/.gemini/config/plugins/aimux"
mkdir -p "$plugin_dir"
ln -s "$source_dir/plugin.json" "$source_dir/hooks.json" "$source_dir/aimux-hook.sh" "$plugin_dir/"
```

Start a new `agy` session inside tmux so Antigravity loads `hooks.json`.

The plugin tracks the root conversation via `aimux session` and ignores subagent
hooks (`conversationId != rootConversationId`):

- `SessionStart` registers the session as `idle`.
- `PreInvocation` marks it `working`.
- `PreToolUse` / `PostToolUse` on `ask_question` marks it `blocked` while
  waiting for an answer and returns it to `working` afterward.
- `Stop` marks the session `done` once `fullyIdle` is `true`, and keeps it
  `working` while background tasks or subagents are still active.
