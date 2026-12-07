import type {
  CallCaption,
  CallEnd,
  CallEvent,
  CallPhase,
  CallTask,
  CallTokens,
} from "./protocol"

export interface CallSnapshot {
  sessionId: string
  phase: CallPhase
  callId: string
  provider: string
  model: string
  startedAt: number | null
  muted: boolean
  mutePending: boolean
  captions: CallCaption[]
  captionBytes: number
  tasks: CallTask[]
  usageSeconds: number
  tokens?: CallTokens
  error?: { code: string; message: string }
  ended?: CallEnd
}
export const isCallActive = (state: CallSnapshot) =>
  state.phase !== "idle" && state.phase !== "ended"
export const isTaskActive = (task: CallTask) =>
  !["done", "failed", "stopped"].includes(task.status)
export function initialCall(sessionId = ""): CallSnapshot {
  return {
    sessionId,
    phase: "idle",
    callId: "",
    provider: "",
    model: "",
    startedAt: null,
    muted: false,
    mutePending: false,
    captions: [],
    captionBytes: 0,
    tasks: [],
    usageSeconds: 0,
  }
}
export function reduceCall(
  state: CallSnapshot,
  event: CallEvent,
  now: number,
): CallSnapshot {
  switch (event.type) {
    case "call.started":
      if (state.callId && state.callId !== event.payload.call_id)
        throw new Error("Call identity changed")
      return {
        ...state,
        callId: event.payload.call_id,
        provider: event.payload.provider,
        model: event.payload.model,
        startedAt: state.startedAt ?? now,
        phase: "listening",
      }
    case "call.state":
      return {
        ...state,
        phase: event.payload.state,
        muted: event.payload.muted ?? state.muted,
        mutePending:
          event.payload.muted === undefined ? state.mutePending : false,
      }
    case "call.caption": {
      const caption = event.payload
      if (
        state.captions
          .slice(-16)
          .some(
            (item) =>
              item.speaker === caption.speaker &&
              item.start_ms === caption.start_ms &&
              item.end_ms === caption.end_ms &&
              item.text === caption.text,
          )
      )
        return state
      const captionBytes =
        state.captionBytes + new TextEncoder().encode(caption.text).length
      if (captionBytes > 1024 * 1024 || state.captions.length >= 65536)
        throw new Error("Call transcript limit reached")
      return { ...state, captionBytes, captions: [...state.captions, caption] }
    }
    case "call.task": {
      const task = event.payload
      const old = state.tasks.find((item) => item.task_id === task.task_id)
      if (
        old &&
        (old.revision > task.revision ||
          (old.revision === task.revision &&
            !isTaskActive(old) &&
            isTaskActive(task)))
      )
        return state
      if (!old && state.tasks.length >= 1024)
        throw new Error("Call task limit reached")
      return {
        ...state,
        tasks: old
          ? state.tasks.map((item) =>
              item.task_id === task.task_id ? task : item,
            )
          : [...state.tasks, task],
      }
    }
    case "call.usage":
      return {
        ...state,
        usageSeconds: Math.max(state.usageSeconds, event.payload.seconds ?? 0),
        tokens: event.payload.tokens ?? state.tokens,
      }
    case "call.ended":
      return {
        ...state,
        phase: "ended",
        ended: event.payload,
        mutePending: false,
        usageSeconds: Math.max(state.usageSeconds, event.payload.usage_s),
        tokens: event.payload.tokens ?? state.tokens,
      }
    case "error":
      return { ...state, error: event.payload }
    default:
      return state
  }
}
