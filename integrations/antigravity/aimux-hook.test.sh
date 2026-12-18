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

ws='"workspacePaths":["/home/u/repo"],"artifactDirectoryPath":"/home/u/.brain","conversationId":"conv-1"'
run_case "ask_question" pretool "{$ws,\"toolCall\":{\"name\":\"ask_question\",\"args\":{}}}" "{}" "session conv-1 blocked"
run_case "run_command_bypass" pretool "{$ws,\"toolCall\":{\"name\":\"run_command\",\"args\":{\"BypassSandbox\":true,\"CommandLine\":\"git status\"}}}" "{}" "session conv-1 blocked"
run_case "run_command_sandboxed" pretool "{$ws,\"toolCall\":{\"name\":\"run_command\",\"args\":{\"BypassSandbox\":false,\"CommandLine\":\"go test\"}}}" "{}" ""
run_case "run_command_default" pretool "{$ws,\"toolCall\":{\"name\":\"run_command\",\"args\":{\"CommandLine\":\"go test\"}}}" "{}" ""
run_case "edit_in_workspace" pretool "{$ws,\"toolCall\":{\"name\":\"edit_file\",\"args\":{\"Path\":\"/home/u/repo/ui.go\"}}}" "{}" ""
run_case "edit_in_artifacts" pretool "{$ws,\"toolCall\":{\"name\":\"edit_file\",\"args\":{\"Path\":\"/home/u/.brain/plan.md\"}}}" "{}" ""
run_case "edit_prefix_trap" pretool "{$ws,\"toolCall\":{\"name\":\"edit_file\",\"args\":{\"Path\":\"/home/u/repo2/ui.go\"}}}" "{}" "session conv-1 blocked"
run_case "write_outside" pretool "{$ws,\"toolCall\":{\"name\":\"write_file\",\"args\":{\"Path\":\"/home/u/other/file.txt\"}}}" "{}" "session conv-1 blocked"
run_case "other_tool" pretool "{$ws,\"toolCall\":{\"name\":\"read_file\",\"args\":{\"Path\":\"/etc/hosts\"}}}" "{}" ""
run_case "post_tool_working" working "{$ws,\"toolCall\":{\"name\":\"run_command\",\"args\":{}}}" "{}" "session conv-1 working"
run_case "stop_done" stop "{$ws,\"fullyIdle\":true}" '{"decision":"allow"}' "session conv-1 done"
run_case "stop_working" stop "{$ws,\"fullyIdle\":false}" '{"decision":"allow"}' "session conv-1 working"
