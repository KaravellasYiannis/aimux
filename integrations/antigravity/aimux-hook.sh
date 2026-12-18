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

other_session_active() {
  [[ -n "$conversation_id" && "$conversation_id" =~ ^[A-Za-z0-9_-]+$ ]] || return 1
  local raw pad decoded rest
  raw="$(tmux show-options -p -v -t "$TMUX_PANE" @aimux_sessions 2>/dev/null || true)"
  [[ -n "$raw" ]] || return 1
  pad=$(( (4 - ${#raw} % 4) % 4 ))
  case "$pad" in
    1) raw="${raw}=" ;;
    2) raw="${raw}==" ;;
    3) raw="${raw}===" ;;
  esac
  decoded="$(printf '%s' "$raw" | base64 -d 2>/dev/null || true)"
  [[ -n "$decoded" ]] || return 1
  rest="$(printf '%s' "$decoded" | sed -E "s/\"${conversation_id}\":\{[^}]*\}//g")"
  [[ "$rest" == *'"Status":"working"'* || "$rest" == *'"Status":"blocked"'* ]]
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

needs_user_input() {
  [[ -n "$payload" ]] || return 1
  if command -v jq >/dev/null 2>&1; then
    jq -e '
      (.toolCall.name // "") as $name |
      if $name == "ask_question" then
        true
      elif $name == "run_command" then
        (.toolCall.args.BypassSandbox == true or .toolCall.args.BypassSandbox == "true")
      elif ($name == "edit_file" or $name == "write_file") then
        (.toolCall.args.Path // "") as $path |
        ((.workspacePaths // []) + [(.artifactDirectoryPath // empty)]) as $roots |
        ($path != "" and (
          ($roots | map(rtrimstr("/")) | any(. as $root | $root != "" and ($path == $root or ($path | startswith($root + "/")))))
          | not
        ))
      else
        false
      end
    ' >/dev/null 2>&1 <<<"$payload"
    return $?
  fi
  [[ "$payload" == *'"name":"ask_question"'* || "$payload" == *'"name": "ask_question"'* ]]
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
  pretool)
    if needs_user_input; then
      set_status blocked
    fi
    printf '{}\n'
    ;;
  working|blocked)
    set_status "$action"
    printf '{}\n'
    ;;
  stop)
    if [[ "$payload" == *'"fullyIdle":false'* || "$payload" == *'"fullyIdle": false'* ]] && ! other_session_active; then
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
