<div align="center">

# aimux

**A tmux dashboard for coding agents.**
See live status across every session · Preview output · Type directly into blocked panes · Color-coded tmux tabs.

</div>

https://github.com/user-attachments/assets/a91ff32a-b927-4b36-b0c8-cf40bb562fad

---

## Why aimux?

Running multiple coding agents across tmux sessions quickly turns into tab-hunting to see which agent finished, which one is still working, and which one is blocked waiting for approval.

aimux brings every agent into one fast tmux popup and keeps your status bar in sync:

- **Project-grouped picker & live preview** — Lists agents across all tmux sessions grouped by Git repository, showing live status, animated working-row shimmer, current branch, and `+added/-removed` diff stats alongside a live pane preview.
- **Unblock without leaving the picker** — Press `i` to forward keys directly into the previewed pane and approve permissions or answer prompts live without switching windows.
- **Instant search & session jump** — Press `/` to filter agents by title, project, session, branch, or status, or switch to the `Active` tab (`Tab`), then hit `Enter` to jump straight to that pane.
- **Color-coded tabs & auto-acknowledge** — Optional tmux formatting colors agent windows by state, shows global `[working blocked idle done]` counts in `status-right`, and automatically marks `done` panes as `idle` when you focus them.
- **Cross-session toasts** — Optional floating notifications (tmux 3.8+) alert your active terminal whenever a background agent finishes or blocks.

---

## Agent States

Adapters use `TMUX` and `TMUX_PANE` to target the agent's pane.

| State | Picker Marker | Tmux Tab | Command | Meaning |
| :---: | :---: | :---: | --- | --- |
| `working` | Yellow `⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏` | Yellow | `aimux set working` | Agent is actively running |
| `blocked` | Red `●` | Red | `aimux set blocked` | Waiting for user input or approval |
| `done` | Green `●` | Green | `aimux set done` | Finished with unobserved output |
| `idle` | Dim `○` | Gray | `aimux set idle` | Registered, no unobserved output |
| *(exited)* | — | Default | `aimux clear` | Unregisters pane when agent exits |

---

## Controls

| Key | Action |
| :---: | --- |
| Click, `j` / `k`, or `↑` / `↓` | Select agent |
| `/` | Search agents by title, project, session, branch, or status |
| `Tab` / `Shift+Tab` or `←` / `→` | Switch between `All` and `Active` |
| `gg` / `G` | Select the first / last agent |
| `Enter` | Switch tmux client to the selected pane |
| `i` | Enter input mode and forward keys to the live preview pane |
| `Esc` | Exit input mode or search, or quit the picker |
| `Ctrl+u` / `Ctrl+d` | Scroll preview |
| `Ctrl+s` | Mark the selected `done` agent as seen without switching to it |
| `Ctrl+x` | Kill the selected pane immediately, without confirmation |
| `?` | Show or hide the key guide |
| `q` / `Ctrl+c` | Quit the picker |

In input mode, use arrow keys and `Enter` to answer a blocked agent's prompt directly inside the preview without leaving the picker.

---

## Quickstart

> [!IMPORTANT]
> For `aimux` to work, you need **both** the [tmux configuration](#2-integrate-with-tmux) in place **and** the [agent hook](#3-agent-hooks) installed for the coding agent you use.
>
> **Easiest setup:** point your coding agent at this repository and tell it:
> `setup aimux for <agent>` (for example, `setup aimux for opencode`).

### 1. Install

Requires Go 1.27.1+ and tmux (3.8+ for floating toasts):

```sh
mkdir -p "$HOME/.local/bin"
go build -o "$HOME/.local/bin/aimux" .
```

Make sure `~/.local/bin` is on the `PATH` used by your agents.

---

### 2. Integrate with tmux

Add the core binding and focus/exit hooks to `~/.tmux.conf` (or `~/.config/tmux/tmux.conf`):

```tmux
bind -N "Show agent dashboard" a run-shell -C 'display-popup -E -c "#{client_name}" -w 75% -h 70% -x C -y C -e "AIMUX_CLIENT=#{client_name}" "\"\$HOME/.local/bin/aimux\" pick"'

set -g focus-events on
set-hook -g 'pane-focus-in[82]' 'run-shell -b "\"$HOME/.local/bin/aimux\" acknowledge \"#{hook_pane}\""'
set-hook -g 'pane-died[82]' 'run-shell -b "\"$HOME/.local/bin/aimux\" clear \"#{hook_pane}\""'
```

#### Optional: color-coded tabs

```tmux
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

#### Optional: status counts

Counts are ordered `[working blocked idle done]`. If you already use `status-right`, append `#(...)` to it instead:

```tmux
set -g status-interval 1
set -g status-right '#(~/.local/bin/aimux count)'
```

#### Optional: floating toasts

Show alerts for `done` and `blocked` panes in the most recently active tmux terminal, including across sessions. By default, alerts are skipped when that terminal is already focused on the pane that triggered the toast. Add `--force` after `toast` to show alerts even on the focused pane:

```tmux
set-hook -g @aimux-toast {
    run-shell -b '"$HOME/.local/bin/aimux" toast --force #{?#{==:#{@aimux_status},blocked},blocked,done} #{hook_pane}'
}
```

> [!NOTE]
> Completely restart the tmux server for all configuration changes to take effect.

---

### 3. Agent Hooks

- **OpenCode:** [Install the V2 terminal plugin](integrations/opencode/README.md).
- **Copilot CLI:** [Install the hook and extension](integrations/copilot/README.md).
- **Codex CLI:** Install [the hooks](integrations/codex/hooks.json) as `~/.codex/hooks.json` (or `$CODEX_HOME/hooks.json`). If the file already exists, merge the entries into its `hooks` object and trust them in `/hooks`.
- **Antigravity CLI:** [Install the hook plugin](integrations/antigravity/README.md).
