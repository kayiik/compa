import { afterEach, describe, expect, it, vi } from "vitest"

import type { CaptureOptions } from "./audio-io/audio-io"
import { HandsFreeController } from "./hands-free"
import { NoSpeechError } from "./voice-client"

const controllers: HandsFreeController[] = []
afterEach(() => {
  controllers.forEach((controller) => controller.end(false))
  controllers.length = 0
  vi.useRealTimers()
})

function harness() {
  let onFrame: CaptureOptions["onFrame"] = () => {}
  let playback = 0
  const dispose = vi.fn()
  const capture = vi.fn(async (options: CaptureOptions) => {
    onFrame = options.onFrame
    return { dispose, level: () => 0 }
  })
  const send = vi.fn().mockResolvedValue(true)
  const stopTask = vi.fn(() => true)
  const transcribe = vi.fn().mockResolvedValue("hello")
  const speak = vi.fn<(text: string, signal: AbortSignal) => Promise<void>>(
    () => new Promise<void>(() => {}),
  )
  const onError = vi.fn()
  const controller = new HandsFreeController({
    capture,
    send,
    stopTask,
    transcribe,
    speak,
    playbackLevel: () => playback,
    onError,
  })
  controllers.push(controller)
  const frames = (count: number, level: number) => {
    for (let i = 0; i < count; i++)
      onFrame(new Int16Array(320).fill(Math.round(level * 32767)))
  }
  const utterance = () => {
    frames(13, 0.3)
    frames(41, 0)
  }
  return {
    controller,
    capture,
    dispose,
    send,
    stopTask,
    transcribe,
    speak,
    onError,
    frames,
    utterance,
    setPlayback: (level: number) => {
      playback = level
    },
  }
}

describe("hands-free lifecycle", () => {
  it("sends speech, streams the first sentence before turn end, and End stops the agent", async () => {
    const h = harness()
    await h.controller.start("session-1")
    h.utterance()
    await vi.waitFor(() =>
      expect(h.send).toHaveBeenCalledWith(
        "hello",
        "session-1",
        expect.any(AbortSignal),
      ),
    )
    expect(h.controller.status).toBe("waiting")
    h.controller.updateReply({
      sessionId: "session-1",
      requestId: "voice-1",
      text: "First sentence. More is coming",
      turnActive: true,
    })
    expect(h.speak).toHaveBeenCalledWith(
      "First sentence.",
      expect.any(AbortSignal),
    )
    expect(h.controller.status).toBe("speaking")
    const signal = h.speak.mock.calls[0][1]
    h.controller.end()
    expect(signal.aborted).toBe(true)
    expect(h.stopTask).toHaveBeenCalledWith("session-1")
    expect(h.dispose).toHaveBeenCalledTimes(1)
    expect(h.controller.status).toBe("idle")
  })

  it("keeps one microphone open, suppresses low-level echo and flushes on 250 ms of speech", async () => {
    const h = harness()
    await h.controller.start("session-1")
    h.utterance()
    await vi.waitFor(() => expect(h.send).toHaveBeenCalledTimes(1))
    h.controller.updateReply({
      sessionId: "session-1",
      requestId: "voice-1",
      text: "An answer.",
      turnActive: true,
    })
    const signal = h.speak.mock.calls[0][1]
    h.setPlayback(0.2)
    h.frames(20, 0.03)
    expect(signal.aborted).toBe(false)
    h.frames(13, 0.3)
    expect(signal.aborted).toBe(true)
    h.controller.updateReply({
      sessionId: "session-1",
      requestId: "voice-1",
      text: "An answer. Do not keep speaking this.",
      turnActive: true,
    })
    expect(h.speak).toHaveBeenCalledTimes(1)
    h.frames(41, 0)
    await vi.waitFor(() => expect(h.send).toHaveBeenCalledTimes(2))
    expect(h.capture).toHaveBeenCalledTimes(1)
  })

  it("does not send a late transcript after End", async () => {
    const h = harness()
    let complete!: (text: string) => void
    h.transcribe.mockImplementation((_blob, signal) => {
      expect(signal.aborted).toBe(false)
      return new Promise<string>((resolve) => {
        complete = resolve
      })
    })
    await h.controller.start("session-1")
    h.utterance()
    const signal = h.transcribe.mock.calls[0][1] as AbortSignal
    h.controller.end()
    expect(signal.aborted).toBe(true)
    complete("too late")
    await Promise.resolve()
    expect(h.send).not.toHaveBeenCalled()
    expect(h.controller.active).toBe(false)
  })

  it("stays listening through silence/no speech and has no 90 second task timeout", async () => {
    const h = harness()
    await h.controller.start("session-1", true)
    h.frames(650, 0)
    expect(h.transcribe).not.toHaveBeenCalled()
    h.transcribe.mockRejectedValueOnce(new NoSpeechError())
    h.utterance()
    await vi.waitFor(() => expect(h.controller.status).toBe("waiting"))
    expect(h.send).not.toHaveBeenCalled()
    expect(h.onError).not.toHaveBeenCalled()
    vi.useFakeTimers()
    vi.advanceTimersByTime(120_000)
    expect(h.controller.active).toBe(true)
  })

  it("releases a microphone whose permission arrives after End", async () => {
    let ready!: (capture: { dispose: () => void; level: () => number }) => void
    const dispose = vi.fn()
    const controller = new HandsFreeController({
      capture: () =>
        new Promise((resolve) => {
          ready = resolve
        }),
      send: vi.fn(),
      stopTask: vi.fn(),
      transcribe: vi.fn(),
      speak: vi.fn(),
      playbackLevel: () => 0,
    })
    const start = controller.start("session-1")
    controller.end()
    ready({ dispose, level: () => 0 })
    expect(await start).toBe(false)
    expect(dispose).toHaveBeenCalledTimes(1)
  })

  it("reports a failed Stop delivery instead of pretending the agent stopped", async () => {
    const h = harness()
    h.stopTask.mockReturnValue(false)
    await h.controller.start("session-1", true)
    h.controller.end()
    expect(h.onError.mock.calls[0][0].name).toBe("HandsFreeStopError")
    expect(h.dispose).toHaveBeenCalledTimes(1)
  })

  it("ends a call fallback or voice-mode handoff without cancelling independent work", async () => {
    const fallback = harness()
    await fallback.controller.start("session-1", true, false)
    fallback.controller.end()
    expect(fallback.stopTask).not.toHaveBeenCalled()
    expect(fallback.dispose).toHaveBeenCalledOnce()
    const handoff = harness()
    await handoff.controller.start("session-2", true)
    handoff.controller.end(false)
    expect(handoff.stopTask).not.toHaveBeenCalled()
    expect(handoff.dispose).toHaveBeenCalledOnce()
  })

  it("cancels a transcript still waiting to reconnect and send", async () => {
    const h = harness()
    h.send.mockImplementation(
      (text: string, session: string, signal: AbortSignal) => {
        expect(text).toBe("hello")
        expect(session).toBe("session-1")
        return new Promise<boolean>((resolve) =>
          signal.addEventListener("abort", () => resolve(false), {
            once: true,
          }),
        )
      },
    )
    await h.controller.start("session-1")
    h.utterance()
    await vi.waitFor(() => expect(h.send).toHaveBeenCalledTimes(1))
    const signal = h.send.mock.calls[0][2] as AbortSignal
    h.controller.end()
    expect(signal.aborted).toBe(true)
    await Promise.resolve()
    expect(h.controller.active).toBe(false)
    expect(h.onError).not.toHaveBeenCalled()
  })
})
