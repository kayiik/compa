import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { openCapture, openPlayback } from "./audio-io"

class TestNode {
  connect = vi.fn()
  disconnect = vi.fn()
}

class TestContext {
  static instances: TestContext[] = []
  static failModule = false
  audioWorklet = {
    addModule: vi
      .fn()
      .mockImplementation(() =>
        TestContext.failModule
          ? Promise.reject(new Error("module failed"))
          : Promise.resolve(),
      ),
  }
  destination = {}
  createMediaStreamSource = () => new TestNode()
  createGain = () => ({ ...new TestNode(), gain: { value: 1 } })
  close = vi.fn().mockResolvedValue(undefined)
  resume = vi.fn().mockResolvedValue(undefined)
  constructor() {
    TestContext.instances.push(this)
  }
}

class TestWorklet extends TestNode {
  static instances: TestWorklet[] = []
  port = {
    onmessage: null as
      ((event: { data: Record<string, unknown> }) => void) | null,
    postMessage: vi.fn(),
  }
  constructor() {
    super()
    TestWorklet.instances.push(this)
  }
}

describe("audio device lifecycle", () => {
  const stop = vi.fn()
  const getUserMedia = vi.fn()
  beforeEach(() => {
    TestContext.instances = []
    TestContext.failModule = false
    TestWorklet.instances = []
    stop.mockReset()
    getUserMedia.mockResolvedValue({ getTracks: () => [{ stop }] })
    vi.stubGlobal("AudioContext", TestContext)
    vi.stubGlobal("AudioWorkletNode", TestWorklet)
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia } })
  })
  afterEach(() => vi.unstubAllGlobals())

  it("requests echo cancellation, emits PCM and releases all microphone resources", async () => {
    const onFrame = vi.fn()
    const input = await openCapture({ rate: 16000, onFrame })
    expect(getUserMedia).toHaveBeenCalledWith({
      audio: {
        channelCount: 1,
        echoCancellation: true,
        noiseSuppression: true,
        autoGainControl: true,
      },
    })
    const node = TestWorklet.instances[0]
    node.port.onmessage?.({
      data: { pcm: new Int16Array([12, -12]).buffer, level: 0.25 },
    })
    expect(onFrame).toHaveBeenCalledWith(new Int16Array([12, -12]))
    expect(input.level()).toBe(0.25)
    input.dispose()
    input.dispose()
    expect(stop).toHaveBeenCalledTimes(1)
    expect(node.disconnect).toHaveBeenCalledTimes(1)
    expect(TestContext.instances[0].close).toHaveBeenCalledTimes(1)
    expect(input.level()).toBe(0)
  })

  it("cleans the microphone and context if loading the worklet fails", async () => {
    TestContext.failModule = true
    await expect(
      openCapture({ rate: 24000, onFrame: vi.fn() }),
    ).rejects.toThrow("module failed")
    expect(stop).toHaveBeenCalledTimes(1)
    expect(TestContext.instances[0].close).toHaveBeenCalledTimes(1)
  })

  it("transfers an owned playback copy and flushes/disposes idempotently", async () => {
    const onError = vi.fn()
    const player = await openPlayback({ rate: 24000, onError })
    const node = TestWorklet.instances[0]
    const pcm = new Int16Array([1, 2])
    player.push(pcm)
    const sent = node.port.postMessage.mock.calls[0][0].pcm
    expect(sent).not.toBe(pcm.buffer)
    expect(new Int16Array(sent)).toEqual(pcm)
    node.port.onmessage?.({ data: { level: 0.5 } })
    expect(player.level()).toBe(0.5)
    player.flush()
    expect(player.level()).toBe(0)
    expect(node.port.postMessage).toHaveBeenLastCalledWith({ type: "flush" })
    node.port.onmessage?.({ data: { error: "playback_overflow" } })
    expect(onError).toHaveBeenCalledTimes(1)
    player.dispose()
    player.dispose()
    expect(node.disconnect).toHaveBeenCalledTimes(1)
    expect(TestContext.instances[0].close).toHaveBeenCalledTimes(1)
  })
})
