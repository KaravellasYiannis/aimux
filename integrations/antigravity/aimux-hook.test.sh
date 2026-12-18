#!/usr/bin/env bash
set -euo pipefail

dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
hook="$dir/aimux-hook.sh"

jq empty "$dir/hooks.json"
jq empty "$dir/plugin.json"

mock="$(mktemp)"
log="$(mktemp)"
trap 'rm -f "$mock" "$log"' EXIT

cat >"$mock" <<EOF
#!/usr/bin/env bash
printf '%s\n' "\$*" >> "$log"
EOF
chmod +x "$mock"

run_case() {
  local name="$1" action="$2" payload="$3" want_out="$4" want_log="$5"
  : > "$log"
  out="$(TMUX=/tmp/fake TMUX_PANE=%99 AIMUX_BIN="$mock" "$hook" "$action" <<<"$payload")"
  got="$(cat "$log")"
  if [[ "$out" != "$want_out" || "$got" != "$want_log" ]]; then
    echo "FAIL $name: out=[$out] want_out=[$want_out] log=[$got] want_log=[$want_log]" >&2
    exit 1
  fi
}

root='"conversationId":"conv-1","rootConversationId":"conv-1"'
sub='"conversationId":"conv-sub","rootConversationId":"conv-1"'

run_case "working" working "{$root}" "{}" "session conv-1 working"
run_case "blocked" blocked "{$root}" "{}" "session conv-1 blocked"
run_case "stop_done" stop "{$root,\"fullyIdle\":true}" '{"decision":"allow"}' "session conv-1 done"
run_case "stop_working" stop "{$root,\"fullyIdle\":false}" '{"decision":"allow"}' "session conv-1 working"
run_case "subagent_working_ignored" working "{$sub}" "{}" ""
run_case "subagent_stop_ignored" stop "{$sub,\"fullyIdle\":true}" '{"decision":"allow"}' ""
