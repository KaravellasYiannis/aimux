# GitHub Copilot CLI adapter

For Copilot CLI 1.0.114, with Node.js and aimux on `PATH`:

```sh
source_dir="$PWD/integrations/copilot"
copilot_home="${COPILOT_HOME:-$HOME/.copilot}"
mkdir -p "$copilot_home/extensions/aimux" "$copilot_home/hooks"
ln -s "$source_dir/extension.mjs" "$source_dir/state.mjs" "$copilot_home/extensions/aimux/"
ln -s "$source_dir/aimux.json" "$copilot_home/hooks/aimux.json"
```

Start `copilot --experimental` in tmux, or enable experimental features once
with `/settings experimental on`. Copilot supplies the extension SDK; no npm
install is needed. `AIMUX_BIN` can override the executable path.

The extension reports user-input, elicitation, and plan approval events. For
tool approvals, the [Copilot notification hook](https://docs.github.com/en/copilot/reference/hooks-reference#notification)
confirms a real prompt. The extension then queries the pending request IDs and
removes each as Copilot resolves it. Automatic permission decisions do not
count as `blocked`. The integration never sends an approval or logs prompts.

Use one interactive Copilot instance per pane. Only the selected session's
completion is acknowledged on focus (verified with Copilot CLI 1.0.117).
The extension clears state on ordinary exit and detects when its Linux
launcher dies. Force-killing the extension itself can leave stale state until
the pane is closed or `aimux clear` is run. If the Copilot sandbox blocks
the notification hook from reaching the extension's local socket, approval
status is unavailable; aimux does not change sandbox or approval settings.
