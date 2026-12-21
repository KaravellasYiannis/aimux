import { setTimeout as delay } from "node:timers/promises";

export function follow(session, write, onShutdown) {
  let phase = "idle";
  let published, closed;
  let permissions = new Set();
  const questions = new Set();
  let completedDuringRead, readAgain;

  function publish() {
    const status = permissions.size || questions.size ? "blocked" : phase;
    if (status !== published) {
      published = status;
      write(status);
    }
  }

  function stop() {
    if (closed) return;
    closed = true;
    unsubscribe();
  }

  async function permissionPrompt() {
    if (closed) return;
    if (completedDuringRead) {
      readAgain = true;
      return;
    }
    let retries = 2;
    completedDuringRead = new Set();
    do {
      readAgain = false;
      try {
        // The CLI's notification confirms a real dialog but contains no request ID.
        const { items } = await session.rpc.permissions.pendingRequests();
        if (!closed) {
          permissions = new Set(items.map(item => item.requestId)
            .filter(id => id && !completedDuringRead.has(id)));
          publish();
        }
      } catch {
        if (!closed && retries > 0) {
          retries--;
          await delay(50);
          readAgain = true;
        }
      }
    } while (!closed && readAgain);
    completedDuringRead = undefined;
  }

  const unsubscribe = session.on(({ type, data, agentId, checkpoint }) => {
    if (closed || checkpoint) return;
    const id = data?.requestId;
    switch (type) {
      case "assistant.turn_start":
        if (!agentId) phase = "working";
        break;
      case "session.idle":
        // The runtime can go idle between Autopilot continuations.
        if (!agentId && phase === "working" && (data?.mode !== "autopilot" || data.aborted)) {
          phase = "done";
        }
        break;
      case "session.autopilot_stopped":
        if (!agentId && phase === "working") phase = "done";
        break;
      case "session.shutdown":
        onShutdown();
        return;
      case "permission.completed":
        completedDuringRead?.add(id);
        permissions.delete(id);
        break;
      case "user_input.requested":
      case "elicitation.requested":
      case "exit_plan_mode.requested":
        if (id) questions.add(`${type}:${id}`);
        break;
      case "user_input.completed":
      case "elicitation.completed":
      case "exit_plan_mode.completed":
        questions.delete(`${type.replace(".completed", ".requested")}:${id}`);
        break;
      default:
        return;
    }
    publish();
  });

  publish();
  return { permissionPrompt, stop };
}
