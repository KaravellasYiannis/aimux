# aimux

`aimux` is a tmux dashboard for coding agents. It lists registered agent panes,
shows their status and elapsed time, previews their output, and can forward
keyboard input to the selected pane.

## Install

Requires Go and tmux. The popup and focus-hook configuration below has been
tested with tmux 3.8.

```sh
go build -o ~/.local/bin/aimux .
```

Make sure `~/.local/bin` is on the `PATH` used by your agents.

## Tmux

Add this to `~/.tmux.conf`:

```txt
# Prefix + a opens the dashboard on the client that pressed the key.
bind a run-shell -C 'display-popup -E -c "#{client_name}" -w 75% -h 70% -e "AIMUX_CLIENT=#{client_name}" "\"\$HOME/.local/bin/aimux\" pick"'

# Completed output becomes idle when its pane is focused.
set -g focus-events on
set-hook -g 'pane-focus-in[82]' 'run-shell -b "\"$HOME/.local/bin/aimux\" acknowledge \"#{hook_pane}\""'
set-hook -g 'pane-died[82]' 'run-shell -b "\"$HOME/.local/bin/aimux\" clear \"#{hook_pane}\""'
```

Optional `[directory ▶]` tmux tab names when the active pane is registered.
The symbols are `▶` working, `!` blocked, `✓` done, and `○` idle:

```txt
set -gw automatic-rename on
set -gw @aimux_tab_symbol '#{?#{==:#{@aimux_status},working},▶,#{?#{==:#{@aimux_status},blocked},!,#{?#{==:#{@aimux_status},done},✓,○}}}'
set -gw automatic-rename-format '#{?#{&&:#{@aimux_status},#{!:#{pane_dead}}},[#{b:pane_current_path} #{E:@aimux_tab_symbol}],#{b:pane_current_path}}'
set -g window-status-format ' #I:#{?automatic-rename,#{s/[#]/\0\0/:#{E:automatic-rename-format}},#W} '
set -g window-status-current-format ' #I:#{?automatic-rename,#{s/[#]/\0\0/:#{E:automatic-rename-format}},#W} '
```

Optional `[working blocked idle done]` status-bar counts (colors are included):

```txt
set -g status-right '#(~/.local/bin/aimux count) ...rest of your configuration...'
```

Reload tmux with `tmux source-file ~/.tmux.conf`.

## Agent Hooks

Adapters must pass the agent's `TMUX` and `TMUX_PANE` environment. Without
both, status writes are ignored rather than targeting another pane. Adapters
report this lifecycle:

```sh
aimux set idle     # registered, no unobserved output
aimux set working  # agent is running
aimux set blocked  # waiting for user input
aimux set done     # stopped with unobserved output
aimux clear        # agent exited
```

These transitions should be automatic and configured by hooks. A missing
`@aimux_status` means the pane is not registered. `aimux acknowledge` changes
only `done` to `idle`; blocked panes stay blocked until the adapter observes
that the request is no longer pending. Repeated reports don't reset the timer.

### OpenCode

Use the [OpenCode V2 terminal plugin](integrations/opencode/README.md). It
tracks the sessions shown in the local TUI, not all activity on the shared
server. Pending permission requests and questions take precedence over
working state.

### GitHub Copilot CLI

Use the [Copilot hook and extension](integrations/copilot/README.md). The
extension tracks outstanding dialog IDs and uses the permission-prompt hook to
distinguish actual permission dialogs from automatically allowed tools.

## Controls

| Key | Action |
| --- | --- |
| `j` / `k` | Select agent |
| `Enter` | Switch to its pane |
| `Ctrl+u` / `Ctrl+d` | Scroll preview |
| `Ctrl+s` | Mark the selected `done` session as seen without switching to it |
| `i` | Forward input to the pane |
| `Esc` | Leave input mode |
| `q` | Quit |

## Checks

After building, run `bash tests/tmux.sh ~/.local/bin/aimux` for the pane-state
checks against an isolated tmux server. The adapter READMEs link to their
lifecycle tests.
