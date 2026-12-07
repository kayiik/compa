import { describe, expect, it, vi } from "vitest"

import { SpeechQueue } from "./speech-queue"

function deferred() {
  let resolve!: () => void
  const promise = new Promise<void>((done) => {
    resolve = done
  })
  return { promise, resolve }
}

describe("sentence playback", () => {
  it("starts immediately and plays sentences in order", async () => {
    const first = deferred()
    const second = deferred()
    const speak = vi
      .fn()
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise)
    const idle = vi.fn()
    const queue = new SpeechQueue({ speak, onIdle: idle })
    queue.enqueue("First.")
    queue.enqueue("Second.")
    expect(speak).toHaveBeenCalledTimes(1)
    expect(speak.mock.calls[0][0]).toBe("First.")
    first.resolve()
    await Promise.resolve()
    expect(speak.mock.calls[1][0]).toBe("Second.")
    expect(queue.active).toBe(true)
    second.resolve()
    await Promise.resolve()
    expect(queue.active).toBe(false)
    expect(idle).toHaveBeenCalledTimes(1)
  })

  it("aborts and drops old work without late completion interrupting new playback", async () => {
    const old = deferred()
    const current = deferred()
    const speak = vi
      .fn()
      .mockReturnValueOnce(old.promise)
      .mockReturnValueOnce(current.promise)
    const idle = vi.fn()
    const queue = new SpeechQueue({ speak, onIdle: idle })
    queue.enqueue("Old.")
    queue.enqueue("Never speak this.")
    const signal = speak.mock.calls[0][1] as AbortSignal
    queue.flush()
    expect(signal.aborted).toBe(true)
    queue.enqueue("New.")
    old.resolve()
    await Promise.resolve()
    expect(speak.mock.calls.map((call) => call[0])).toEqual(["Old.", "New."])
    expect(queue.active).toBe(true)
    expect(idle).not.toHaveBeenCalled()
    current.resolve()
    await Promise.resolve()
    expect(idle).toHaveBeenCalledTimes(1)
  })

  it("reports synthesis failure once and discards later sentences", async () => {
    const fail = new Error("synthesis failed")
    const speak = vi.fn().mockRejectedValue(fail)
    const onError = vi.fn()
    const queue = new SpeechQueue({ speak, onError })
    queue.enqueue("First.")
    queue.enqueue("Do not continue.")
    await Promise.resolve()
    expect(speak).toHaveBeenCalledTimes(1)
    expect(onError).toHaveBeenCalledWith(fail)
    expect(queue.active).toBe(false)
  })
})
