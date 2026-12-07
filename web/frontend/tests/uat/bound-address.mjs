export const extensionAddress =
  /^UAT_EXTENSION_URL=http:\/\/127\.0\.0\.1:([1-9][0-9]*)\r?$/m
export const launcherAddress =
  />> http:\/\/(?:localhost|127\.0\.0\.1):([1-9][0-9]*) <<\r?$/m

// Both programs report only after netbind/listen holds the OS-selected port.
// Accumulate a bounded tail because stdout chunks need not be complete lines.
export function waitForBoundURL(child, pattern, label, timeoutMs = 20_000) {
  const matches = new RegExp(
    pattern.source,
    pattern.flags.includes("g") ? pattern.flags : pattern.flags + "g",
  )
  return new Promise((resolve, reject) => {
    let output = ""
    const cleanup = () => {
      clearTimeout(timer)
      child.stdout.removeListener("data", onData)
      child.removeListener("error", onError)
      child.removeListener("exit", onExit)
    }
    const onError = () => {
      cleanup()
      reject(new Error(`${label} failed to start`))
    }
    const onExit = () => {
      cleanup()
      reject(new Error(`${label} exited before reporting its bound address`))
    }
    const onData = (chunk) => {
      output = (output + chunk.toString()).slice(-8192)
      for (const match of output.matchAll(matches)) {
        if (Number(match[1]) > 0 && Number(match[1]) <= 65535) {
          cleanup()
          resolve(`http://127.0.0.1:${Number(match[1])}`)
          return
        }
      }
    }
    const timer = setTimeout(() => {
      cleanup()
      reject(new Error(`${label} bound-address deadline exceeded`))
    }, timeoutMs)
    child.stdout.on("data", onData)
    child.once("error", onError)
    child.once("exit", onExit)
    if (child.exitCode !== null || child.signalCode !== null) onExit()
  })
}
