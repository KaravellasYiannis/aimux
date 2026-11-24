import assert from "node:assert/strict"
import { setImmediate } from "node:timers/promises"
import { test } from "node:test"
import { trackPane } from "./adapter.js"

function setup(t) {
  const writes = []
  const reads = []
  let pending
  let listener
  const source = { invalidate() {}, sync() {}, list() { return [] } }
  const stop = trackPane({
    ui: { router: { current: () => ({ type: "session", sessionID: "local" }) } },
    data: {
      listen(fn) { listener = fn; return () => {} },
      session: {
        root: (id) => id,
        family: () => [],
        status: () => "idle",
        form: source,
        permission: {
          ...source,
          sync: () => new Promise(resolve => reads.push(ids => {
            pending = ids.map(id => ({ id }))
            resolve()
          })),
          list: () => pending,
        },
      },
    },
  }, async (args) => { writes.push(args.join(" ")); return true })
  t.after(stop)
  return {
    writes, reads,
    emit: (type, data = {}) => listener({ details: { type, data: { sessionID: "local", ...data } } }),
  }
}

test("reconnect ignores a pending-request snapshot from the old connection", async (t) => {
  const { writes, reads, emit } = setup(t)
  emit("server.connected")
  reads[0](["old"])
  await setImmediate()
  assert.equal(reads.length, 2)
  reads[1]([])
  await setImmediate()
  assert.deepEqual(writes, ["set idle"])
})

test("execution ending during a pending read schedules a new snapshot", async (t) => {
  const { writes, reads, emit } = setup(t)
  emit("session.execution.ended")
  reads[0](["stale"])
  await setImmediate()
  assert.equal(reads.length, 2)
  reads[1]([])
  await setImmediate()
  assert.deepEqual(writes, ["set idle", "set done"])
})

test("a reply during sync keeps a completed request out of the snapshot", async (t) => {
  const { writes, reads, emit } = setup(t)
  emit("permission.replied", { requestID: "completed" })
  reads[0](["completed"])
  await setImmediate()
  assert.deepEqual(writes, ["set idle"])
})
