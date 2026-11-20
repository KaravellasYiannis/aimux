import assert from "node:assert/strict"
import { test } from "node:test"
import { trackPane } from "./adapter.js"

const flush = () => new Promise(setImmediate)

function pane(routeID, execute = async () => true) {
  const writes = []
  const active = new Set()
  const requests = { permission: new Map(), form: new Map() }
  let route = { type: "session", sessionID: routeID }
  let listener
  const source = (kind) => ({
    list: (id) => requests[kind].get(id),
    sync: async () => {},
    invalidate() {},
  })
  const session = {
    family: () => [],
    root: (id) => id,
    status: (id) => active.has(id) ? "running" : "idle",
    permission: source("permission"),
    form: source("form"),
  }
  const close = trackPane({
    ui: { router: { current: () => route } },
    data: {
      session,
      listen(fn) {
        listener = fn
        return () => { listener = undefined }
      },
    },
  }, (args) => {
    writes.push(args.join(" "))
    return execute(args)
  })
  return {
    close, session, requests, writes,
    show(id) { route = { type: "session", sessionID: id } },
    emit(type, data) {
      if (type === "session.execution.started") active.add(data.sessionID)
      if (type === "session.execution.succeeded") active.delete(data.sessionID)
      listener?.({ details: { type, data } })
    },
  }
}

test("a pane follows its own route and retains a busy family until all requests settle", async () => {
  const left = pane("left")
  const right = pane("right")
  const emit = async (type, data) => {
    for (const p of [left, right]) p.emit(type, data)
    await flush()
  }
  try {
    await emit("session.execution.started", { sessionID: "left" })
    await emit("session.created", { sessionID: "child", parentID: "left" })
    await emit("session.execution.started", { sessionID: "child" })
    await emit("permission.asked", { sessionID: "child", id: "same-id" })
    await emit("form.created", { form: { sessionID: "child", id: "same-id" } })
    await emit("form.created", { form: { sessionID: "global", id: "unowned" } })
    left.show("other")
    await emit("session.execution.succeeded", { sessionID: "left" })
    await emit("permission.replied", { sessionID: "child", requestID: "same-id" })
    assert.deepEqual(left.writes, ["set idle", "set working", "set blocked"])
    await emit("form.cancelled", { sessionID: "child", id: "same-id" })
    await emit("session.execution.succeeded", { sessionID: "child" })
    await emit("session.execution.started", { sessionID: "left" })
    assert.deepEqual(left.writes, ["set idle", "set working", "set blocked", "set working", "set done"])
    assert.deepEqual(right.writes, ["set idle"])
  } finally {
    await Promise.all([left.close(), right.close()])
  }
  assert.equal(left.writes.at(-1), "clear")
  assert.equal(right.writes.at(-1), "clear")
})

test("reconnect retains pending requests until a successful refresh, and live replies win races", async (t) => {
  const p = pane("root")
  t.after(p.close)
  await flush()
  p.emit("permission.asked", { sessionID: "root", id: "p" })
  await flush()
  p.session.permission.sync = async () => { throw Error("offline") }
  p.emit("server.connected", {})
  await flush()
  assert.equal(p.writes.at(-1), "set blocked")

  let finish
  p.session.permission.sync = () => new Promise((resolve) => { finish = resolve })
  p.requests.permission.set("root", [{ id: "p" }])
  p.emit("server.connected", {})
  p.emit("permission.replied", { sessionID: "root", requestID: "p" })
  finish()
  await flush()
  p.session.permission.sync = async () => {}
  p.emit("server.connected", {})
  await flush()
  assert.deepEqual(p.writes, ["set idle", "set blocked", "set done"])
})

test("a stopped turn remains blocked until a missing reply is confirmed by the server", async (t) => {
  const p = pane("root")
  t.after(p.close)
  await flush()
  p.emit("session.execution.started", { sessionID: "root" })
  p.emit("permission.asked", { sessionID: "root", id: "p" })
  await flush()

  let finish
  p.session.permission.sync = () => new Promise((resolve) => { finish = resolve })
  p.emit("session.execution.succeeded", { sessionID: "root" })
  assert.equal(p.writes.at(-1), "set blocked")
  finish()
  await flush()
  assert.equal(p.writes.at(-1), "set done")
})

test("cleanup waits for an in-flight set and does not publish after clear", async () => {
  let finish
  const p = pane("root", ([command]) => command === "set"
    ? new Promise((resolve) => { finish = resolve })
    : Promise.resolve(true))
  p.emit("session.execution.started", { sessionID: "root" })
  const closing = p.close()
  assert.deepEqual(p.writes, ["set idle"])
  finish(true)
  await closing
  assert.deepEqual(p.writes, ["set idle", "clear"])
})
