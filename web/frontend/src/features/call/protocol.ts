export type CallPhase =
  | "idle"
  | "connecting"
  | "listening"
  | "speaking"
  | "working"
  | "ending"
  | "ended"
export type CallTaskStatus =
  | "running"
  | "steered"
  | "waiting_approval"
  | "waiting_answer"
  | "done"
  | "failed"
  | "stopped"
export interface CallTask {
  task_id: string
  request: string
  revision: number
  status: CallTaskStatus
  stop_requested?: boolean
}
export interface CallCaption {
  speaker: "owner" | "assistant"
  text: string
  start_ms: number
  end_ms: number
}
export interface CallTokens {
  prompt_tokens: number
  response_tokens: number
  total_tokens: number
  cached_tokens?: number
  thought_tokens?: number
}
export interface CallEnd {
  reason: string
  confirmed: boolean
  duration_s: number
  usage_s: number
  fallback: "none" | "hands_free"
  error_code?: string
  message?: string
  tokens?: CallTokens
  record_failed?: boolean
}

export interface CallRecord {
  id: string
  session_id: string
  started_at: string
  ended_at: string
  duration_s: number
  usage_s: number
  confirmed: boolean
  reason: string
  provider: string
  model: string
  captions: CallCaption[] | null
  task_ids: string[] | null
  tokens?: CallTokens
}
export type CallEvent =
  | {
      type: "call.started"
      payload: { call_id: string; provider: string; model: string }
    }
  | {
      type: "call.state"
      payload: { state: Exclude<CallPhase, "idle" | "ending">; muted?: boolean }
    }
  | { type: "call.caption"; payload: CallCaption }
  | { type: "call.task"; payload: CallTask }
  | { type: "call.flush" }
  | { type: "call.usage"; payload: { seconds?: number; tokens?: CallTokens } }
  | { type: "call.ended"; payload: CallEnd }
  | { type: "error"; payload: { code: string; message: string } }
  | { type: "pong" }

const phases = new Set([
  "connecting",
  "listening",
  "speaking",
  "working",
  "ended",
])
const taskStates = new Set([
  "running",
  "steered",
  "waiting_approval",
  "waiting_answer",
  "done",
  "failed",
  "stopped",
])
const record = (value: unknown): value is Record<string, unknown> =>
  !!value && typeof value === "object" && !Array.isArray(value)
const text = (value: unknown, max = 200): value is string =>
  typeof value === "string" && value.length <= max
const count = (value: unknown): value is number =>
  typeof value === "number" && Number.isFinite(value) && value >= 0
function tokens(value: unknown): value is CallTokens {
  return (
    record(value) &&
    count(value.prompt_tokens) &&
    count(value.response_tokens) &&
    count(value.total_tokens) &&
    (value.cached_tokens === undefined || count(value.cached_tokens)) &&
    (value.thought_tokens === undefined || count(value.thought_tokens))
  )
}

/** The socket is session-bound. Malformed data ends it instead of crossing chats. */
export function parseCallEvent(
  raw: string,
  sessionId: string,
): CallEvent | null {
  if (raw.length > 64 * 1024) throw new Error("Invalid call frame")
  const frame: unknown = JSON.parse(raw)
  if (
    !record(frame) ||
    !text(frame.type, 64) ||
    (frame.session_id !== undefined && frame.session_id !== sessionId)
  )
    throw new Error("Invalid call frame")
  const p = frame.payload
  switch (frame.type) {
    case "pong":
    case "call.flush":
      return { type: frame.type }
    case "call.started":
      if (
        record(p) &&
        text(p.call_id) &&
        p.call_id &&
        text(p.provider) &&
        text(p.model, 500)
      )
        return {
          type: frame.type,
          payload: p as unknown as Extract<
            CallEvent,
            { type: "call.started" }
          >["payload"],
        }
      break
    case "call.state":
      if (
        record(p) &&
        typeof p.state === "string" &&
        phases.has(p.state) &&
        (p.muted === undefined || typeof p.muted === "boolean")
      )
        return {
          type: frame.type,
          payload: p as unknown as Extract<
            CallEvent,
            { type: "call.state" }
          >["payload"],
        }
      break
    case "call.caption":
      if (
        record(p) &&
        (p.speaker === "owner" || p.speaker === "assistant") &&
        text(p.text, 8192) &&
        count(p.start_ms) &&
        count(p.end_ms) &&
        p.end_ms >= p.start_ms
      )
        return { type: frame.type, payload: p as unknown as CallCaption }
      break
    case "call.task":
      if (
        record(p) &&
        text(p.task_id) &&
        p.task_id &&
        text(p.request, 8192) &&
        count(p.revision) &&
        Number.isInteger(p.revision) &&
        p.revision > 0 &&
        typeof p.status === "string" &&
        taskStates.has(p.status) &&
        (p.stop_requested === undefined ||
          typeof p.stop_requested === "boolean")
      )
        return { type: frame.type, payload: p as unknown as CallTask }
      break
    case "call.usage":
      if (
        record(p) &&
        (p.seconds === undefined || count(p.seconds)) &&
        (p.tokens === undefined || tokens(p.tokens))
      )
        return {
          type: frame.type,
          payload: p as unknown as { seconds?: number; tokens?: CallTokens },
        }
      break
    case "call.ended":
      if (
        record(p) &&
        text(p.reason) &&
        typeof p.confirmed === "boolean" &&
        count(p.duration_s) &&
        count(p.usage_s) &&
        (p.fallback === "none" || p.fallback === "hands_free") &&
        (p.error_code === undefined || text(p.error_code, 64)) &&
        (p.message === undefined || text(p.message, 2048)) &&
        (p.tokens === undefined || tokens(p.tokens))
      )
        return { type: frame.type, payload: p as unknown as CallEnd }
      break
    case "error":
      if (record(p) && text(p.code, 64) && text(p.message, 2048))
        return {
          type: frame.type,
          payload: p as unknown as { code: string; message: string },
        }
      break
    default:
      return null
  }
  throw new Error("Invalid call frame")
}

export function encodePCM(pcm: Int16Array): ArrayBuffer {
  const data = new ArrayBuffer(pcm.length * 2)
  const view = new DataView(data)
  pcm.forEach((sample, index) => view.setInt16(index * 2, sample, true))
  return data
}
export function decodePCM(data: ArrayBuffer): Int16Array {
  if (!data.byteLength || data.byteLength > 1920 || data.byteLength % 2)
    throw new Error("Invalid call audio")
  const view = new DataView(data)
  return Int16Array.from({ length: data.byteLength / 2 }, (_, index) =>
    view.getInt16(index * 2, true),
  )
}
