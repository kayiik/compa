import assert from "node:assert/strict"
import { spawn } from "node:child_process"
import { EventEmitter } from "node:events"
import { createServer } from "node:net"
import { PassThrough } from "node:stream"

import test from "node:test"

import {
  extensionAddress,
  launcherAddress,
  waitForBoundURL,
} from "./bound-address.mjs"

test(
  "address discovery reads a split startup line while the child holds port 0",
  { timeout: 5000 },
  async (t) => {
    const child = spawn(
      process.execPath,
      [
        "-e",
        `const http = require('node:http'); const server = http.createServer((req,res) => res.end('ready')); server.listen(0,'127.0.0.1',() => {process.stdout.write('UAT_EXTENSION_'); setTimeout(() => console.log('URL=http://127.0.0.1:' + server.address().port), 1)});`,
      ],
      { stdio: ["ignore", "pipe", "pipe"] },
    )
    const exited = new Promise((resolve) => child.once("exit", resolve))
    try {
      const url = await waitForBoundURL(
        child,
        extensionAddress,
        "fixture",
        3000,
      )
      assert.equal(
        await (await fetch(url, { signal: AbortSignal.timeout(2000) })).text(),
        "ready",
      )
      const contender = createServer()
      t.after(() => {
        if (contender.listening) contender.close()
      })
      await assert.rejects(
        new Promise((resolve, reject) => {
          contender.once("error", reject)
          contender.listen(Number(new URL(url).port), "127.0.0.1", resolve)
        }),
        { code: "EADDRINUSE" },
      )
      contender.close()
    } finally {
      child.kill()
      await exited
    }
  },
)

const fakeChild = () =>
  Object.assign(new EventEmitter(), {
    stdout: new PassThrough(),
    exitCode: null,
    signalCode: null,
  })

test("launcher marker is validated; premature exit and missing address reject", async () => {
  const child = fakeChild()
  const pending = waitForBoundURL(child, launcherAddress, "launcher", 1000)
  child.stdout.write("    >> http://localhost:65536 <<\n")
  child.stdout.write("    >> http://localhost:23456 <<\n")
  assert.equal(await pending, "http://127.0.0.1:23456")
  assert.equal(child.stdout.listenerCount("data"), 0)
  const exited = fakeChild()
  const rejected = waitForBoundURL(exited, extensionAddress, "fixture", 1000)
  exited.emit("exit", 1)
  await assert.rejects(rejected, /exited before reporting/)
  await assert.rejects(
    waitForBoundURL(fakeChild(), extensionAddress, "fixture", 10),
    /deadline exceeded/,
  )
})
