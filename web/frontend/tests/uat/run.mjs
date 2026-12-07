import { spawn } from "node:child_process"
import { fileURLToPath, pathToFileURL } from "node:url"

const projects = ["desktop-chromium", "mobile-chromium"]
const harness = fileURLToPath(new URL("./harness.mjs", import.meta.url))

async function runProject(project) {
  await new Promise((resolve, reject) => {
    const child = spawn(process.execPath, [harness], {
      env: { ...process.env, COMPA_UAT_PROJECT: project },
      stdio: "inherit",
      detached: process.platform !== "win32",
    })
    let forceTimer
    let stopDeadline
    let stopping = false
    const stop = () => {
      if (stopping) return
      stopping = true
      stopDeadline = setTimeout(() => {
        cleanup()
        reject(
          new Error(
            `UAT ${project} process-tree cleanup exceeded its deadline`,
          ),
        )
      }, 10000)
      if (process.platform === "win32") {
        const killer = spawn(
          "taskkill",
          ["/PID", String(child.pid), "/T", "/F"],
          { stdio: "ignore" },
        )
        killer.on("error", () => {})
      } else {
        try {
          process.kill(-child.pid, "SIGTERM")
        } catch {}
        forceTimer = setTimeout(() => {
          try {
            process.kill(-child.pid, "SIGKILL")
          } catch {}
        }, 5000)
      }
    }
    const deadline = setTimeout(stop, 15 * 60 * 1000)
    process.once("SIGINT", stop)
    process.once("SIGTERM", stop)
    const cleanup = () => {
      clearTimeout(deadline)
      if (!stopping) clearTimeout(forceTimer)
      clearTimeout(stopDeadline)
      process.removeListener("SIGINT", stop)
      process.removeListener("SIGTERM", stop)
    }
    child.once("error", (error) => {
      cleanup()
      reject(error)
    })
    child.once("exit", (code) => {
      cleanup()
      if (code === 0 && !stopping) resolve()
      else
        reject(
          new Error(
            `UAT ${project} ${stopping ? "was stopped or exceeded its deadline" : `failed (${code})`}`,
          ),
        )
    })
  })
}

// Each invocation of harness.mjs allocates a different runRoot/home/workspace
// and service set. The default command no longer shares state between devices.
export async function runUATProjects({
  project = process.env.COMPA_UAT_PROJECT,
  runner = runProject,
} = {}) {
  const selected = project ? [project] : projects
  if (selected.some((value) => !projects.includes(value)))
    throw new Error("Unknown COMPA_UAT_PROJECT")
  for (const value of selected) await runner(value)
}

if (
  process.argv[1] &&
  import.meta.url === pathToFileURL(process.argv[1]).href
) {
  try {
    await runUATProjects()
  } catch (error) {
    console.error(error.message)
    process.exitCode = 1
  }
}
