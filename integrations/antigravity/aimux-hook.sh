#!/usr/bin/env bash
set -u

action="${1:-}"
aimux_bin="${AIMUX_BIN:-$HOME/.local/bin/aimux}"

payload=""
if [[ ! -t 0 ]]; then
  payload="$(cat)"
fi

conversation_id=""
if [[ "$payload" =~ \"conversationId\"[[:space:]]*:[[:space:]]*\"([^\"]+)\" ]]; then
  conversation_id="${BASH_REMATCH[1]}"
fi

root_conversation_id=""
if [[ "$payload" =~ \"rootConversationId\"[[:space:]]*:[[:space:]]*\"([^\"]+)\" ]]; then
  root_conversation_id="${BASH_REMATCH[1]}"
fi

if [[ -n "$root_conversation_id" && -n "$conversation_id" && "$conversation_id" != "$root_conversation_id" ]]; then
  if [[ "$action" == "stop" ]]; then
    printf '{"decision":"allow"}\n'
  else
    printf '{}\n'
  fi
  exit 0
fi

run_aimux() {
  if [[ -x "$aimux_bin" ]]; then
    "$aimux_bin" "$@" >/dev/null 2>&1 || true
  elif command -v aimux >/dev/null 2>&1; then
    aimux "$@" >/dev/null 2>&1 || true
  fi
}

in_tmux() {
  [[ -n "${TMUX:-}" && "${TMUX_PANE:-}" =~ ^%[0-9]+$ ]]
}

set_status() {
  local status="$1"
  in_tmux || return 0
  if [[ -n "$conversation_id" ]]; then
    run_aimux session "$conversation_id" "$status"
  else
    run_aimux set "$status"
  fi
}

case "$action" in
  idle)
    if in_tmux; then
      current="$(tmux show-options -p -v -t "$TMUX_PANE" @aimux_status 2>/dev/null || true)"
      if [[ "$current" != "working" && "$current" != "blocked" ]]; then
        run_aimux clear
      fi
    fi
    set_status idle
    printf '{}\n'
    ;;
  working|blocked)
    set_status "$action"
    printf '{}\n'
    ;;
  stop)
    if [[ "$payload" == *'"fullyIdle":false'* || "$payload" == *'"fullyIdle": false'* ]]; then
      set_status working
    else
      set_status done
    fi
    printf '{"decision":"allow"}\n'
    ;;
  *)
    printf '{}\n'
    ;;
esac
