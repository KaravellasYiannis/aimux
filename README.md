# aimux

`aimux` is a tmux dashboard for coding agents. It lists registered agent panes,
shows their status and elapsed time, previews their output, and can forward
keyboard input to the selected pane.

## Install

Requires Go 1.27.1 or later and tmux. The popup and focus-hook configuration
below has been tested with tmux 3.8.

```sh
mkdir -p "$HOME/.local/bin"
go build -o "$HOME/.local/bin/aimux" .
```

Make sure `~/.local/bin` is on the `PATH` used by your agents.

## Tmux

Add this to your tmux config (`~/.tmux.conf` or `~/.config/tmux/tmux.conf`):

```txt
bind -N "Show agent dashboard" a run-shell -C 'display-popup -E -c "#{client_name}" -w 75% -h 70% -x C -y C -e "AIMUX_CLIENT=#{client_name}" "\"\$HOME/.local/bin/aimux\" pick"'

set -g focus-events on
set-hook -g 'pane-focus-in[82]' 'run-shell -b "\"$HOME/.local/bin/aimux\" acknowledge \"#{hook_pane}\""'
set-hook -g 'pane-died[82]' 'run-shell -b "\"$HOME/.local/bin/aimux\" clear \"#{hook_pane}\""'
```

The dashboard, tmux tabs, and status-bar counts use yellow for working, red
for blocked, and green for done. Idle stays neutral. Optional color-coded
tabs appear when the active pane is registered. An asterisk marks the active
window.

```txt
set -gw automatic-rename on
set -g window-status-separator ' '
set -g window-status-current-style none
set -gw @aimux_tab_bg '#{?#{==:#{@aimux_status},working},yellow,#{?#{==:#{@aimux_status},blocked},red,#{?#{==:#{@aimux_status},done},green,brightblack}}}'
set -gw @aimux_tab_fg '#{?#{==:#{E:@aimux_tab_bg},brightblack},brightwhite,black}'
set -gw @aimux_agent_name '#{&&:#{@aimux_status},#{&&:#{!:#{pane_dead}},#{!:#{m:docker*,#{pane_current_command}}}}}'
set -gw @aimux_tab_name '#{?automatic-rename,#{?#{E:@aimux_agent_name},#[push-default]#[fg=#{E:@aimux_tab_fg}#,bg=#{E:@aimux_tab_bg}]#I:#{b;qh:pane_current_path}#{?window_active,*, }#[default]#[pop-default],#I:#{s/[#]/\0\0/:#{E:automatic-rename-format}}#{?window_active,*, }},#I:#W#{?window_active,*, }}'
set -gw automatic-rename-format '#{?#{m:docker*,#{pane_current_command}},@#{b:pane_current_path}@,#{?#{&&:#{!:#{E:@aimux_agent_name}},#{m:*ssh*,#{pane_current_command}}},@#{b:pane_current_path},#{b:pane_current_path}}}'
set -g window-status-format '#[fg=default]#{E:@aimux_tab_name}'
set -g window-status-current-format '#[fg=default]#{E:@aimux_tab_name}'
```

Optional color-coded `[working blocked idle done]` status-bar counts, refreshed
every second. If you already have a `status-right`, add the `#(...)` to it.

```txt
set -g status-interval 1
set -g status-right '#(~/.local/bin/aimux count)'
```

Reload tmux with `tmux source-file` followed by the path to your config.

### Toasts (tmux 3.8+)

Run `aimux toast` for a green alert or `aimux toast blocked` for a red one.
Both show the current pane's session and title without changing its agent status.

To show alerts automatically when a background agent finishes or needs input:

```tmux
set-hook -g @aimux-toast {
    if-shell -F '#{&&:#{session_attached},#{!:#{&&:#{window_active},#{pane_active}}}}' {
        run-shell -b '"$HOME/.local/bin/aimux" toast #{q:@aimux_status} #{hook_pane}'
    }
}
```

## Agent Hooks

Adapters must pass the agent's `TMUX` and `TMUX_PANE` environment. Without
both, status writes are ignored rather than targeting another pane. Adapters
report this lifecycle:

| Command | State |
| --- | --- |
| `aimux set idle` | Registered, no unobserved output |
| `aimux set working` | Agent is running |
| `aimux set blocked` | Waiting for user input |
| `aimux set done` | Stopped with unobserved output |
| `aimux clear` | Agent exited |

These transitions should be automatic and configured by hooks. A missing
`@aimux_status` means the pane is not registered. `aimux acknowledge` changes
only `done` to `idle`; blocked panes stay blocked until the adapter observes
that the request is no longer pending. Repeated reports don't reset the timer.
Status commands report tmux failures with a nonzero exit code. In particular,
`list` and `count` do not report an empty inventory when tmux is unreachable.

### OpenCode

Use the [OpenCode V2 terminal plugin](integrations/opencode/README.md). It
tracks the sessions shown in the local TUI, not all activity on the shared
server. Pending permission requests and questions take precedence over
working state.

### GitHub Copilot CLI

Use the [Copilot hook and extension](integrations/copilot/README.md). The
extension tracks outstanding dialog IDs and uses the permission-prompt hook to
distinguish actual permission dialogs from automatically allowed tools.

### Codex CLI

Install [the Codex hooks](integrations/codex/hooks.json) as
`~/.codex/hooks.json` (or `$CODEX_HOME/hooks.json` if set). If that file already
exists, merge the entries into its `hooks` object. In Codex, open `/hooks` to
review and trust the aimux hooks; Codex skips untrusted hooks. They register
sessions, report work and permission prompts, mark stops and interrupts as
done, and clear the pane on session end.

## Controls

| Key | Action |
| --- | --- |
| `j` / `k` or arrow keys | Select agent |
| `G` | Select the last agent |
| `Enter` | Switch to its pane |
| `Ctrl+u` / `Ctrl+d` | Scroll preview |
| `Ctrl+s` | Mark the selected `done` session as seen without switching to it |
| `Ctrl+x` | Kill the selected pane immediately, without confirmation |
| `i` | Forward input to the pane |
| `Esc` | Leave input mode, or quit if already in the dashboard |
| `q` / `Ctrl+c` | Quit the dashboard when not in input mode |
