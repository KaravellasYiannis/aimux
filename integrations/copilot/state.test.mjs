import assert from "node:assert/strict";
import { test } from "node:test";
import { follow } from "./state.mjs";

function fixture() {
  let handler;
  const reads = [];
  const states = [];
  const session = {
    on(callback) {
      handler = callback;
      return () => { handler = undefined; };
    },
    rpc: {
      permissions: {
        pendingRequests: () => new Promise(resolve => {
          reads.push((...ids) => resolve({ items: ids.map(requestId => ({ requestId })) }));
        }),
      },
    },
  };
  return {
    ...follow(session, status => states.push(status)),
    emit: (type, data, agentId) => handler?.({ type, data, agentId }),
    reply: (...ids) => reads.shift()(...ids),
    states,
  };
}

test("only genuine pending dialogs block; each completion removes only its own request", async () => {
  const f = fixture();
  f.emit("assistant.turn_start");
  f.emit("permission.requested", { requestId: "auto" });
  f.emit("permission.completed", { requestId: "auto" });
  assert.deepEqual(f.states, ["idle", "working"]);

  const read = f.permissionPrompt();
  f.reply("one", "two");
  await read;
  f.emit("elicitation.requested", { requestId: "question" });
  f.emit("user_input.requested", { requestId: "question" }, "child");
  f.emit("permission.completed", { requestId: "one" });
  f.emit("permission.completed", { requestId: "unknown" });
  f.emit("elicitation.completed", { requestId: "question" });
  f.emit("permission.completed", { requestId: "two" });
  assert.deepEqual(f.states, ["idle", "working", "blocked"]);

  f.emit("user_input.completed", { requestId: "question" }, "child");
  f.emit("session.idle", { mode: "interactive" }, "child");
  f.emit("session.idle", { mode: "autopilot" });
  f.emit("session.autopilot_stopped");
  f.close();
  assert.deepEqual(f.states, ["idle", "working", "blocked", "working", "done", "clear"]);
});

test("late notifications and stale RPC replies cannot restore a resolved dialog", async () => {
  const f = fixture();
  f.emit("assistant.turn_start");
  const read = f.permissionPrompt();
  f.emit("permission.completed", { requestId: "finished" });
  f.emit("session.idle", { mode: "interactive", aborted: true });
  f.reply("finished");
  await read;

  const delayed = f.permissionPrompt();
  f.reply();
  await delayed;
  assert.deepEqual(f.states, ["idle", "working", "done"]);

  const closing = f.permissionPrompt();
  f.emit("session.shutdown");
  f.emit("assistant.turn_start");
  f.reply("old");
  await closing;
  f.close();
  assert.deepEqual(f.states, ["idle", "working", "done", "clear"]);
});

test("stop does not erase a live dialog, and a new turn works again after done", () => {
  const f = fixture();
  f.emit("assistant.turn_start");
  f.emit("elicitation.requested", { requestId: "one" });
  f.emit("session.idle", { mode: "interactive" });
  assert.deepEqual(f.states, ["idle", "working", "blocked"]);
  f.emit("elicitation.completed", { requestId: "one" });
  f.emit("assistant.turn_start");
  assert.deepEqual(f.states, ["idle", "working", "blocked", "done", "working"]);
});

test("a second notification refreshes an in-flight snapshot", async () => {
  const f = fixture();
  const first = f.permissionPrompt();
  await f.permissionPrompt();
  f.reply("one");
  await Promise.resolve();
  f.reply("one", "two");
  await first;
  f.emit("permission.completed", { requestId: "one" });
  assert.deepEqual(f.states, ["idle", "blocked"]);
  f.emit("permission.completed", { requestId: "two" });
  assert.deepEqual(f.states, ["idle", "blocked", "idle"]);
});
