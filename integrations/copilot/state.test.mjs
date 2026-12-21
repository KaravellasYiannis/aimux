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

test("plan approval and user input block until their own completion", () => {
  const states = [];
  let emit;
  follow({
    on(listener) { emit = listener; },
  }, status => states.push(status));
  const data = { requestId: "request" };

  emit({ type: "assistant.turn_start" });
  emit({ type: "exit_plan_mode.requested", data });
  assert.deepEqual(states, ["idle", "working", "blocked"]);

  emit({ type: "user_input.requested", data });
  emit({ type: "exit_plan_mode.completed", data });
  assert.equal(states.at(-1), "blocked");

  emit({ type: "user_input.completed", data });
  assert.deepEqual(states, ["idle", "working", "blocked", "working"]);
});

test("a confirmed permission prompt survives a transient lookup failure", async () => {
  const states = [];
  let emit;
  let reads = 0;
  const observer = follow({
    on(listener) { emit = listener; },
    rpc: {
      permissions: {
        async pendingRequests() {
          if (++reads === 1) throw new Error("temporary failure");
          return { items: [{ requestId: "shown" }, { requestId: "finished" }] };
        },
      },
    },
  }, status => states.push(status));

  emit({ type: "assistant.turn_start" });
  emit({ type: "permission.requested", data: { requestId: "auto" } });
  emit({ type: "permission.completed", data: { requestId: "auto" } });
  assert.deepEqual(states, ["idle", "working"]);

  const lookup = observer.permissionPrompt();
  emit({ type: "permission.completed", data: { requestId: "finished" } });
  await lookup;
  assert.deepEqual(states, ["idle", "working", "blocked"]);

  emit({ type: "permission.completed", data: { requestId: "shown" } });
  assert.deepEqual(states, ["idle", "working", "blocked", "working"]);
});
