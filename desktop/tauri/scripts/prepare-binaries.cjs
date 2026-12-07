const { spawnSync } = require("node:child_process")
const fs = require("node:fs")
const path = require("node:path")

const desktopDir = path.resolve(__dirname, "..")
const repoDir = path.resolve(desktopDir, "../..")
const binariesDir = path.join(desktopDir, "src-tauri", "binaries")

function rustHostTriple() {
  const candidates = [
    process.env.RUSTC,
    process.env.USERPROFILE
      ? path.join(process.env.USERPROFILE, ".cargo", "bin", "rustc.exe")
      : null,
    "rustc",
  ].filter(Boolean)
  let result
  for (const rustc of candidates) {
    result = spawnSync(rustc, ["-vV"], {
      encoding: "utf8",
      cwd: repoDir,
    })
    if (result.status === 0) break
  }
  if (result.status !== 0) {
    throw new Error(result.stderr || "rustc -vV failed")
  }
  const match = /^host:\s*(\S+)$/m.exec(result.stdout)
  if (!match) throw new Error("could not determine the Rust host triple")
  return match[1]
}

fs.mkdirSync(binariesDir, { recursive: true })

const triple = rustHostTriple()
const extension = process.platform === "win32" ? ".exe" : ""
const shellName = `compa-${triple}${extension}`
const kernelName = `compa-kernel-${triple}${extension}`

for (const [name, pkg] of [
  [shellName, "./web/backend"],
  [kernelName, "./cmd/compa-kernel"],
]) {
  const result = spawnSync("go", ["build", "-trimpath", "-o", path.join(binariesDir, name), pkg], {
    cwd: repoDir,
    encoding: "utf8",
    stdio: "inherit",
  })
  if (result.status !== 0) throw new Error(`failed to build ${name}`)
}
