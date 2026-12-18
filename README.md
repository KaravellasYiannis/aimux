# aimux

A tmux dashboard for coding agents: see their status, preview output, and jump
to or type into a pane.

![The aimux picker listing OpenCode sessions and previewing a completed task](assets/aimux-picker.png)

https://github.com/user-attachments/assets/714ed83b-9ebe-4e94-a011-c44cdf0ade37

## Install

Requires Go 1.27.1+ and tmux (3.8+ for toasts).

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

### Optional: color-coded tabs

![Neovim in tmux with green, red, gray, and yellow tabs for agent states](assets/aimux-nvim.png)

```txt
set -gw automatic-rename on
set -g window-status-separator ' '
set -g window-status-current-style none
set -gw @aimux_tab_bg '#{?#{==:#{@aimux_status},working},yellow,#{?#{==:#{@aimux_status},blocked},red,#{?#{==:#{@aimux_status},done},green,brightblack}}}'
set -gw @aimux_tab_fg '#{?#{==:#{E:@aimux_tab_bg},brightblack},brightwhite,black}'
set -gw @aimux_agent_name '#{&&:#{@aimux_status},#{!:#{pane_dead}}}'
set -gw @aimux_tab_name '#{?automatic-rename,#{?#{E:@aimux_agent_name},#[push-default]#[fg=#{E:@aimux_tab_fg}#,bg=#{E:@aimux_tab_bg}]#I:#{b;qh:pane_current_path}#{?window_active,*, }#[default]#[pop-default],#I:#{s/[#]/\0\0/:#{E:automatic-rename-format}}#{?window_active,*, }},#I:#W#{?window_active,*, }}'
set -g window-status-format '#[fg=default]#{E:@aimux_tab_name}'
set -g window-status-current-format '#[fg=default]#{E:@aimux_tab_name}'
```

### Optional: status counts

Counts are ordered `[working blocked idle done]`. If you already use
`status-right`, add the `#(...)` to it instead.

![Live tmux status bar with green done, red blocked, gray idle, and yellow working tabs, and aimux counts of 1 working, 1 blocked, 4 idle, and 1 done](assets/aimux-status-bar.png)

```txt
set -g status-interval 1
set -g status-right '#(~/.local/bin/aimux count)'
```

### Optional: toasts

Show alerts for `done` and `blocked` panes in the most recently active tmux
terminal, including across sessions. By default, alerts are skipped when that
terminal is focused on the pane that triggered the toast. Add `--force` after
`toast` to show alerts even on the focused pane.

![A green aimux toast announcing that an OpenCode task has finished](assets/aimux-toast.png)

```sh
set-hook -g @aimux-toast {
    run-shell -b '"$HOME/.local/bin/aimux" toast --force #{?#{==:#{@aimux_status},blocked},blocked,done} #{hook_pane}'
}
```

> [!note]
> Completely restart the tmux server for all the changes to take effect
## Agent Hooks

Adapters use `TMUX` and `TMUX_PANE` to target the agent's pane.

| Command | State |
| --- | --- |
| `aimux set idle` | Registered, no unobserved output |
| `aimux set working` | Agent is running |
| `aimux set blocked` | Waiting for user input |
| `aimux set done` | Stopped with unobserved output |
| `aimux clear` | Agent exited |

- **OpenCode:** [Install the V2 terminal plugin](integrations/opencode/README.md).
- **Copilot CLI:** [Install the hook and extension](integrations/copilot/README.md).
- **Codex CLI:** Install [the hooks](integrations/codex/hooks.json) as
  `~/.codex/hooks.json` (or `$CODEX_HOME/hooks.json`). If the file already exists,
  merge the entries into its `hooks` object. Trust them in `/hooks`.
- **Antigravity CLI:** [Install the hook plugin](integrations/antigravity/README.md).

## Controls

| Key | Action |
| --- | --- |
| Click an agent, `j` / `k`, or `↑` / `↓` | Select agent |
| `Tab` or `←` / `→` | Switch between All and Active |
| `gg` / `G` | Select the first / last agent |
| `Enter` | Switch to its pane |
| `Ctrl+u` / `Ctrl+d` | Scroll preview |
| `Ctrl+s` | Mark the selected `done` session as seen without switching to it |
| `Ctrl+x` | Kill the selected pane immediately, without confirmation |
| `i` | Forward input to the pane |
| `Esc` | Leave input mode, or quit if already in the dashboard |
| `?` | Show or hide the key guide |
| `q` / `Ctrl+c` | Quit the dashboard when not in input mode |

In input mode, use the arrow keys and `Enter` to answer a blocked agent's
question without leaving the picker.
