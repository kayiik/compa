import { openCapture, openPlayback } from "@/features/voice/audio-io/audio-io"

import {
  type CallEnd,
  type CallTask,
  decodePCM,
  encodePCM,
  parseCallEvent,
} from "./protocol"
import {
  type CallSnapshot,
  initialCall,
  isCallActive,
  reduceCall,
} from "./store"

interface StartOptions {
  sessionId: string
  selection?: string
  module?: string
  language?: string
  fallback?: "none" | "hands_free"
}
type Capture = { dispose: () => void; setMuted?: (value: boolean) => void }
type Playback = {
  push: (pcm: Int16Array) => void
  flush: () => void
  dispose: () => void
}
interface Dependencies {
  socket: (url: string) => WebSocket
  capture: (options: Parameters<typeof openCapture>[0]) => Promise<Capture>
  playback: (options: Parameters<typeof openPlayback>[0]) => Promise<Playback>
  now: () => number
}
interface Options {
  onChange: (state: CallSnapshot) => void
  onEnded?: (sessionId: string, state: CallSnapshot) => void
  onTask?: (sessionId: string, callId: string, task: CallTask) => void
  dependencies?: Partial<Dependencies>
}
interface Connection {
  options: StartOptions
  socket?: WebSocket
  input?: Capture
  output?: Playback
  closed: boolean
  ending: boolean
  started: boolean
  muted: boolean
  setupTimer?: number
  endTimer?: number
  pingTimer?: number
  lastFrame: number
}

/** One foreground call, no automatic reconnection or action replay. A detached
 * session can finish its bounded close handshake without affecting a new chat. */
export class CallClient {
  private options: Options
  private dependencies: Dependencies
  private current: Connection | null = null
  private state = initialCall()
  constructor(options: Options) {
    this.options = options
    this.dependencies = {
      socket: (url) => new WebSocket(url),
      capture: openCapture,
      playback: openPlayback,
      now: Date.now,
      ...options.dependencies,
    }
  }
  snapshot() {
    return this.state
  }
  private update(state: CallSnapshot) {
    this.state = state
    this.options.onChange(state)
  }
  setSession(sessionId: string) {
    if (this.state.sessionId === sessionId) return
    this.end()
    this.current = null
    this.update(initialCall(sessionId))
  }
  async start(options: StartOptions): Promise<boolean> {
    if ((this.current && !this.current.closed) || isCallActive(this.state))
      return false
    const connection: Connection = {
      options,
      closed: false,
      ending: false,
      started: false,
      muted: false,
      lastFrame: this.dependencies.now(),
    }
    this.current = connection
    this.update({ ...initialCall(options.sessionId), phase: "connecting" })
    connection.setupTimer = window.setTimeout(
      () => this.fail(connection, "network"),
      20_000,
    )
    try {
      await Promise.all([
        this.dependencies
          .capture({
            rate: 24000,
            onFrame: (pcm) => this.audio(connection, pcm),
          })
          .then((input) => {
            if (connection.closed || connection.ending) input.dispose()
            else connection.input = input
          }),
        this.dependencies
          .playback({
            rate: 24000,
            maxQueuedSeconds: 0.15,
            onError: () => this.fail(connection, "playback"),
          })
          .then((output) => {
            if (connection.closed || connection.ending) output.dispose()
            else connection.output = output
          }),
      ])
      if (connection.closed || connection.ending || this.current !== connection)
        return false
      const address = new URL("/web/call", window.location.href)
      address.protocol = address.protocol === "https:" ? "wss:" : "ws:"
      address.searchParams.set("session_id", options.sessionId)
      const socket = this.dependencies.socket(address.toString())
      connection.socket = socket
      socket.binaryType = "arraybuffer"
      socket.onopen = () => {
        if (connection.closed || connection.ending) {
          socket.close()
          return
        }
        this.send(connection, {
          type: "call.start",
          payload: {
            language: options.language,
            selection: options.selection,
            module: options.module,
          },
        })
      }
      socket.onmessage = ({ data }) => this.message(connection, data)
      socket.onerror = () => this.fail(connection, "network")
      socket.onclose = () => {
        if (!connection.closed)
          this.finish(
            connection,
            this.localEnd(connection, connection.ending ? "owner" : "network"),
          )
      }
      return true
    } catch (error) {
      if (!connection.closed)
        this.fail(
          connection,
          error instanceof DOMException &&
            ["NotAllowedError", "NotFoundError", "SecurityError"].includes(
              error.name,
            )
            ? "microphone"
            : "audio",
        )
      return false
    }
  }
  private send(connection: Connection, message: unknown) {
    if (connection.socket?.readyState !== 1) return false
    try {
      connection.socket.send(JSON.stringify(message))
      return true
    } catch {
      this.fail(connection, "network")
      return false
    }
  }
  private audio(connection: Connection, pcm: Int16Array) {
    if (
      connection.closed ||
      connection.ending ||
      connection.muted ||
      !connection.started ||
      connection.socket?.readyState !== 1
    )
      return
    if (connection.socket.bufferedAmount > 32 * 1024) {
      this.fail(connection, "network")
      return
    }
    try {
      connection.socket.send(encodePCM(pcm))
    } catch {
      this.fail(connection, "network")
    }
  }
  private message(connection: Connection, data: unknown) {
    if (connection.closed) return
    connection.lastFrame = this.dependencies.now()
    try {
      if (data instanceof ArrayBuffer) {
        if (!connection.ending && this.current === connection)
          connection.output?.push(decodePCM(data))
        return
      }
      if (typeof data !== "string") throw new Error("Invalid call data")
      const event = parseCallEvent(data, connection.options.sessionId)
      if (!event) return
      if (event.type === "call.ended") {
        this.finish(connection, event.payload)
        return
      }
      if (connection.ending || this.current !== connection) return
      if (event.type === "call.started" && !connection.started) {
        connection.started = true
        window.clearTimeout(connection.setupTimer)
        connection.pingTimer = window.setInterval(() => {
          if (this.dependencies.now() - connection.lastFrame > 40_000)
            this.fail(connection, "network")
          else this.send(connection, { type: "ping" })
        }, 20_000)
      }
      if (event.type === "call.flush") connection.output?.flush()
      const previousTask =
        event.type === "call.task"
          ? this.state.tasks.find(
              (item) => item.task_id === event.payload.task_id,
            )
          : undefined
      this.update(reduceCall(this.state, event, this.dependencies.now()))
      if (
        event.type === "call.task" &&
        (!previousTask || event.payload.revision > previousTask.revision)
      )
        this.options.onTask?.(
          connection.options.sessionId,
          this.state.callId,
          event.payload,
        )
    } catch {
      this.fail(connection, "protocol")
    }
  }
  mute(muted: boolean) {
    const connection = this.current
    if (
      !connection ||
      !connection.started ||
      connection.ending ||
      connection.closed
    )
      return false
    connection.muted = muted
    connection.input?.setMuted?.(muted)
    this.update({ ...this.state, muted, mutePending: true })
    return this.send(connection, { type: "call.mute", payload: { muted } })
  }
  stopTask(taskId: string) {
    const connection = this.current
    if (
      !connection ||
      !connection.started ||
      connection.ending ||
      connection.closed
    )
      return false
    return this.send(connection, {
      type: "call.stop_task",
      payload: { task_id: taskId },
    })
  }
  end() {
    const connection = this.current
    if (!connection || connection.closed || connection.ending) return
    connection.ending = true
    connection.input?.dispose()
    connection.output?.flush()
    connection.output?.dispose()
    window.clearTimeout(connection.setupTimer)
    window.clearInterval(connection.pingTimer)
    this.update({ ...this.state, phase: "ending" })
    if (!this.send(connection, { type: "call.end" })) {
      this.finish(connection, this.localEnd(connection, "owner"))
      return
    }
    connection.endTimer = window.setTimeout(
      () => this.finish(connection, this.localEnd(connection, "owner")),
      17_000,
    )
  }
  dispose() {
    this.end()
    this.current = null
  }
  dismiss() {
    if (!isCallActive(this.state))
      this.update(initialCall(this.state.sessionId))
  }
  private localEnd(connection: Connection, reason: string): CallEnd {
    return {
      reason,
      confirmed: false,
      duration_s:
        this.state.startedAt !== null
          ? Math.max(0, (this.dependencies.now() - this.state.startedAt) / 1000)
          : 0,
      usage_s: 0,
      fallback: [
        "network",
        "provider",
        "auth",
        "quota",
        "not_configured",
      ].includes(reason)
        ? (connection.options.fallback ?? "none")
        : "none",
      error_code: reason === "owner" ? undefined : reason,
    }
  }
  private fail(connection: Connection, code: string) {
    this.finish(connection, this.localEnd(connection, code))
  }
  private finish(connection: Connection, ended: CallEnd) {
    if (connection.closed) return
    connection.closed = true
    window.clearTimeout(connection.setupTimer)
    window.clearTimeout(connection.endTimer)
    window.clearInterval(connection.pingTimer)
    connection.input?.dispose()
    connection.output?.flush()
    connection.output?.dispose()
    if (connection.socket) {
      connection.socket.onopen =
        connection.socket.onmessage =
        connection.socket.onclose =
        connection.socket.onerror =
          null
      connection.socket.close()
    }
    if (this.current !== connection) return
    const state = reduceCall(
      this.state,
      { type: "call.ended", payload: ended },
      this.dependencies.now(),
    )
    this.update(state)
    this.options.onEnded?.(connection.options.sessionId, state)
  }
}
