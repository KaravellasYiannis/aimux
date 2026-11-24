import assert from "node:assert/strict";
import { test } from "node:test";
import { follow } from "./state.mjs";

test("shutdown delegates cleanup and stopping the observer is idempotent", () => {
  const calls = [];
  let emit;
  const observer = follow({
    on(listener) {
      emit = listener;
      return () => calls.push("unsubscribe");
    },
  }, status => calls.push(status), () => {
    calls.push("shutdown");
    observer.stop();
  });
  emit({ type: "session.shutdown" });
  emit({ type: "assistant.turn_start" });
  observer.stop();
  assert.deepEqual(calls, ["idle", "shutdown", "unsubscribe"]);
});
