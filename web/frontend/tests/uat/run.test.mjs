import assert from "node:assert/strict"

import test from "node:test"

import { runUATProjects } from "./run.mjs"

test("default UAT invokes separate project harnesses in sequence", async () => {
  const seen = []
  await runUATProjects({
    project: "",
    runner: async (project) => {
      seen.push(project)
    },
  })
  assert.deepEqual(seen, ["desktop-chromium", "mobile-chromium"])
})

test("a failed project stops the run before another harness is started", async () => {
  const seen = []
  await assert.rejects(
    () =>
      runUATProjects({
        project: "",
        runner: async (project) => {
          seen.push(project)
          throw new Error("fixture failure")
        },
      }),
    /fixture failure/,
  )
  assert.deepEqual(seen, ["desktop-chromium"])
})
test("explicit project runs once and unknown projects fail before starting", async () => {
  const seen = []
  await runUATProjects({
    project: "mobile-chromium",
    runner: async (project) => {
      seen.push(project)
    },
  })
  assert.deepEqual(seen, ["mobile-chromium"])
  await assert.rejects(
    () =>
      runUATProjects({
        project: "unknown",
        runner: async () => {
          throw new Error("must not start")
        },
      }),
    /Unknown COMPA_UAT_PROJECT/,
  )
})
