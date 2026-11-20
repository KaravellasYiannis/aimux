#!/usr/bin/env bash
# Usage: bash tests/tmux.sh /absolute/path/to/aimux [tmux.conf]
set -euo pipefail
binary=$(realpath "$1")
config=${2:-}
scratch=$(mktemp -d)
socket=$scratch/tmux
export HOME=$scratch
unset TMUX TMUX_PANE
mkdir -p "$HOME/.local/bin"
ln -s "$binary" "$HOME/.local/bin/aimux"
t() { tmux -S "$socket" "$@"; }
trap 't kill-server 2>/dev/null || :; rm -rf -- "$scratch"' EXIT
project="$scratch/project #1"
mkdir -- "$project"
eq() {
  if [[ $1 != "$2" ]]; then
    printf 'Expected %q, got %q\n' "$2" "$1" >&2
    exit 1
  fi
}
pane=$(t -f /dev/null new-session -dPs main -c "$project" -F '#{pane_id}' 'sleep 60')
export TMUX="$(t display-message -p '#{socket_path},#{pid},0')"
shell=$(t split-window -dhP -t "$pane" -c "$project" -F '#{pane_id}' 'sleep 60')
window=$(t display-message -pt "$pane" '#{window_id}')
export TMUX_PANE=$pane
if [[ -n $config ]]; then
  t set-hook -g 'pane-focus-in[1]' 'display-message "existing hook"'
  t source-file "$config"
  t source-file "$config"
  t list-keys -T prefix a | grep -q 'local/bin/aimux'
  t show-hooks -g pane-focus-in | grep -q 'existing hook'
fi

get() { t display-message -pt "$pane" "$1"; }
status() { get '#{@aimux_status}'; }
tab_is() {
  [[ -n $config ]] || return 0
  local index option rendered
  index=$(get '#{window_index}')
  for option in window-status-format window-status-current-format; do
    rendered=$(t display-message -pt "$window" "#{E:$option}")
    eq "${rendered#* }" "$index:$1 "
  done
}
tab_status_is() {
  tab_is "[$directory #[push-default]#[fg=$2]$1#[default]#[pop-default]]"
}
directory=${project##*/}
directory=${directory//#/##}
tab_is "$directory"
env -u TMUX "$binary" set working
TMUX_PANE=wrong "$binary" set working
eq "$("$binary" list)" ""
"$binary" set idle
eq "$(status)" idle
tab_status_is ○ brightblack
"$binary" set working
tab_status_is ▶ green
started=$(get '#{@aimux_started}')
sleep .03
"$binary" set working
eq "$(get '#{@aimux_started}')" "$started"
"$binary" set blocked
[[ $(get '#{@aimux_started}') -gt $started ]]
"$binary" acknowledge "$pane"
eq "$(status)" blocked
tab_status_is '!' red
t select-pane -t "$shell"
tab_is "$directory"
t select-pane -t "$pane"
tab_status_is '!' red
"$binary" set done
eq "$(status)" done
tab_status_is ✓ cyan
"$binary" acknowledge ""
eq "$(status)" done
"$binary" acknowledge "$pane"
eq "$(status)" idle
tab_status_is ○ brightblack
for _ in {1..5}; do
  "$binary" set done
  "$binary" set blocked &
  report=$!
  "$binary" acknowledge "$pane"
  wait "$report"
  eq "$(status)" blocked
done
t new-session -ds other 'sleep 60'
t link-window -s main: -t other:
eq "$("$binary" list | wc -l | tr -d ' ')" 1
TMUX_PANE=$shell "$binary" set working
"$binary" clear
eq "$(status)" ""
tab_is "$directory"
TMUX_PANE=$shell "$binary" clear
eq "$(get '#{pane-border-status}')" off
t rename-window -t "$window" manual
"$binary" set blocked
tab_is manual
t set-option -w -t "$window" remain-on-exit on
t respawn-pane -kt "$pane" 'exit 0'
for ((i=0; i<50; i++)); do
  [[ $(get '#{pane_dead}') == 1 && ( -z $config || -z $(status) ) ]] && break
  sleep .02
done
eq "$(get '#{pane_dead}')" 1
if [[ -n $config ]]; then
  eq "$(status)" ""
fi
eq "$("$binary" list)" ""
