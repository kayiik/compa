import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { CallClient } from "./client"

class Socket {
  readyState = 0
  bufferedAmount = 0
  binaryType = "blob"
  onopen: WebSocket["onopen"] = null
  onmessage: WebSocket["onmessage"] = null
  onclose: WebSocket["onclose"] = null
  onerror: WebSocket["onerror"] = null
  sent: unknown[] = []
  send = vi.fn((value: unknown) => this.sent.push(value))
  close = vi.fn(() => {
    this.readyState = 3
  })
  open() {
    this.readyState = 1
    this.onopen?.call(this as unknown as WebSocket, new Event("open"))
  }
  frame(type: string, payload?: unknown, sessionId = "a") {
    this.data(JSON.stringify({ type, payload, session_id: sessionId }))
  }
  data(data: unknown) {
    this.onmessage?.call(
      this as unknown as WebSocket,
      new MessageEvent("message", { data }),
    )
  }
  lost() {
    this.readyState = 3
    this.onclose?.call(this as unknown as WebSocket, new CloseEvent("close"))
  }
}

function harness() {
  const sockets: Socket[] = []
  const captures: Parameters<
    typeof import("@/features/voice/audio-io/audio-io").openCapture
  >[0][] = []
  const input = { dispose: vi.fn(), setMuted: vi.fn() }
  const output = { dispose: vi.fn(), flush: vi.fn(), push: vi.fn() }
  const capture = vi.fn(
    async (
      options: Parameters<
        typeof import("@/features/voice/audio-io/audio-io").openCapture
      >[0],
    ) => {
      captures.push(options)
      return input
    },
  )
  const playback = vi.fn(async () => output)
  const onEnded = vi.fn()
  const onChange = vi.fn()
  const client = new CallClient({
    onChange,
    onEnded,
    dependencies: {
      socket: () => {
        const socket = new Socket()
        sockets.push(socket)
        return socket as unknown as WebSocket
      },
      capture,
      playback,
      now: Date.now,
    },
  })
  const ready = async (id = "a") => {
    expect(
      await client.start({
        sessionId: id,
        selection: "chat/model",
        fallback: "hands_free",
      }),
    ).toBe(true)
    const socket = sockets.at(-1)!
    socket.open()
    socket.frame(
      "call.started",
      { call_id: `call-${id}`, model: "voice-model", provider: "google" },
      id,
    )
    return socket
  }
  return {
    client,
    sockets,
    captures,
    input,
    output,
    capture,
    playback,
    onEnded,
    onChange,
    ready,
  }
}

describe("session-bound call client", () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(1000)
  })
  afterEach(() => {
    vi.clearAllTimers()
    vi.useRealTimers()
  })
  it("opens devices before spending a provider session and sends only started PCM16 LE", async () => {
    const h = harness()
    await h.client.start({ sessionId: "a", selection: "chat/model" })
    h.captures[0].onFrame(new Int16Array([1, -1]))
    expect(h.sockets[0].sent).toHaveLength(0)
    h.sockets[0].open()
    expect(JSON.parse(h.sockets[0].sent[0] as string)).toMatchObject({
      type: "call.start",
      payload: { selection: "chat/model" },
    })
    h.sockets[0].frame("call.started", {
      call_id: "call-a",
      provider: "google",
      model: "gemini",
    })
    h.captures[0].onFrame(new Int16Array([1, -1]))
    expect([...new Uint8Array(h.sockets[0].sent[1] as ArrayBuffer)]).toEqual([
      1, 0, 255, 255,
    ])
    expect(h.playback).toHaveBeenCalledWith(
      expect.objectContaining({ rate: 24000, maxQueuedSeconds: 0.15 }),
    )
    expect(await h.client.start({ sessionId: "a" })).toBe(false)
    h.client.dispose()
  })
  it("flushes interruption immediately, gates mute locally and waits for its ack", async () => {
    const h = harness()
    const socket = await h.ready()
    socket.data(new Int16Array([1, -1]).buffer)
    expect(h.output.push).toHaveBeenCalledWith(new Int16Array([1, -1]))
    socket.frame("call.flush")
    expect(h.output.flush).toHaveBeenCalledOnce()
    expect(h.client.mute(true)).toBe(true)
    expect(h.input.setMuted).toHaveBeenCalledWith(true)
    expect(h.client.snapshot().mutePending).toBe(true)
    const count = socket.sent.length
    h.captures[0].onFrame(new Int16Array([10]))
    expect(socket.sent).toHaveLength(count)
    socket.frame("call.state", { state: "listening", muted: true })
    expect(h.client.snapshot()).toMatchObject({
      muted: true,
      mutePending: false,
    })
    h.client.dispose()
  })
  it("ends the original session, drops old frames and never falls back in a new chat", async () => {
    const h = harness()
    const old = await h.ready()
    h.client.setSession("b")
    expect(
      old.sent.map((value) =>
        typeof value === "string" ? JSON.parse(value).type : "pcm",
      ),
    ).toContain("call.end")
    expect(h.input.dispose).toHaveBeenCalled()
    await h.ready("b")
    old.frame("call.ended", {
      reason: "network",
      duration_s: 2,
      usage_s: 0,
      confirmed: false,
      fallback: "hands_free",
    })
    expect(h.client.snapshot()).toMatchObject({
      sessionId: "b",
      phase: "listening",
    })
    expect(h.onEnded).not.toHaveBeenCalled()
    h.client.dispose()
  })
  it("cleans late microphone permission results without constructing a socket", async () => {
    const h = harness()
    let resolve!: (value: typeof h.input) => void
    h.capture.mockImplementationOnce(
      () =>
        new Promise((done) => {
          resolve = done
        }),
    )
    const starting = h.client.start({ sessionId: "a" })
    h.client.end()
    resolve(h.input)
    expect(await starting).toBe(false)
    expect(h.input.dispose).toHaveBeenCalled()
    expect(h.output.dispose).toHaveBeenCalled()
    expect(h.sockets).toHaveLength(0)
    expect(h.client.snapshot().ended?.confirmed).toBe(false)
  })
  it("does not reconnect or replay work after loss, and rejects foreign session frames", async () => {
    const h = harness()
    const socket = await h.ready()
    socket.frame(
      "call.caption",
      { speaker: "owner", text: "wrong chat", start_ms: 0, end_ms: 1 },
      "foreign",
    )
    expect(h.client.snapshot()).toMatchObject({
      phase: "ended",
      captions: [],
      ended: { error_code: "protocol", confirmed: false },
    })
    await vi.advanceTimersByTimeAsync(60_000)
    expect(h.sockets).toHaveLength(1)
    expect(h.onEnded).toHaveBeenCalledOnce()
  })
  it("stops audio at End and reports a missing close ack honestly", async () => {
    const h = harness()
    const socket = await h.ready()
    h.client.end()
    expect(h.client.snapshot().phase).toBe("ending")
    socket.data(new Int16Array([1]).buffer)
    expect(h.output.push).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(17_000)
    expect(h.client.snapshot()).toMatchObject({
      phase: "ended",
      ended: { reason: "owner", confirmed: false, fallback: "none" },
    })
    expect(
      socket.sent.filter(
        (value) =>
          typeof value === "string" &&
          JSON.parse(value).type === "call.stop_task",
      ),
    ).toHaveLength(0)
  })
  it("cleans devices and reports permission failure without opening the provider", async () => {
    const h = harness()
    h.capture.mockRejectedValueOnce(
      new DOMException("denied", "NotAllowedError"),
    )
    expect(await h.client.start({ sessionId: "a" })).toBe(false)
    expect(h.client.snapshot().ended?.error_code).toBe("microphone")
    expect(h.output.dispose).toHaveBeenCalled()
    expect(h.sockets).toHaveLength(0)
  })
})
