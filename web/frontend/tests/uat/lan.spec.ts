import { execFile } from "node:child_process"
import fs from "node:fs/promises"
import os from "node:os"
import path from "node:path"

import { expect, test } from "@playwright/test"

const launcher = process.env.COMPA_UAT_LAUNCHER
if (!launcher) throw new Error("UAT launcher is missing")

test("LAN access is refused before binding without a dashboard password", async () => {
  const home = await fs.mkdtemp(path.join(os.tmpdir(), "compa-uat-lan-"))
  try {
    const config = path.join(home, "config.json")
    await fs.writeFile(
      config,
      JSON.stringify({
        agents: {
          defaults: { workspace: path.join(home, "workspace"), model_name: "" },
        },
        gateway: { host: "127.0.0.1", port: 0, log_level: "warn" },
      }),
    )
    const env = Object.fromEntries(
      Object.entries(process.env).filter(
        ([key]) => !key.startsWith("COMPA_") && !/_(API_KEY|TOKEN)$/.test(key),
      ),
    )
    Object.assign(env, { COMPA_HOME: home, COMPA_CONFIG: config })
    const result = await new Promise<{
      code: string | number
      killed: boolean
      refused: boolean
      advertised: boolean
    }>((resolve) => {
      execFile(
        launcher!,
        ["-console", "-no-browser", "-host", "0.0.0.0", "-port", "0", config],
        { env, cwd: home, timeout: 15_000, maxBuffer: 65536 },
        (error, stdout, stderr) => {
          const output = stdout + stderr
          resolve({
            code: error?.code ?? 0,
            killed: error?.killed ?? false,
            refused: output.includes(
              "LAN access needs a dashboard password first",
            ),
            advertised: output.includes("Dashboard address:"),
          })
        },
      )
    })
    // Keep raw output out of assertion diagnostics: a regressed startup could
    // print a one-time setup token, even though this is only an isolated home.
    expect(result).toEqual({
      code: 1,
      killed: false,
      refused: true,
      advertised: false,
    })
  } finally {
    await fs.rm(home, {
      recursive: true,
      force: true,
      maxRetries: 20,
      retryDelay: 100,
    })
  }
})
