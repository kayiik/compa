import { updateChatStore } from "@/store/chat"

import type { CallRecord, CallTask } from "./protocol"
import type { CallSnapshot } from "./store"

export function appendCallRequest(
  sessionId: string,
  callId: string,
  task: CallTask,
) {
  updateChatStore((state) => {
    if (state.activeSessionId !== sessionId) return {}
    const id = `call-input-${callId}-${task.task_id}-${task.revision}`
    if (state.messages.some((message) => message.id === id)) return {}
    return {
      messages: [
        ...state.messages,
        { id, role: "user", content: task.request, timestamp: Date.now() },
      ],
    }
  })
}

export function appendCallRecord(sessionId: string, state: CallSnapshot) {
  const end = state.ended
  if (!state.callId || !end) return
  const started = state.startedAt ?? Date.now()
  const record: CallRecord = {
    id: state.callId,
    session_id: sessionId,
    started_at: new Date(started).toISOString(),
    ended_at: new Date(started + end.duration_s * 1000).toISOString(),
    duration_s: end.duration_s,
    usage_s: end.usage_s,
    confirmed: end.confirmed,
    reason: end.reason,
    provider: state.provider,
    model: state.model,
    captions: state.captions,
    task_ids: state.tasks.map((task) => task.task_id),
    tokens: state.tokens,
  }
  updateChatStore((current) => {
    if (
      current.activeSessionId !== sessionId ||
      current.messages.some((message) => message.call?.id === record.id)
    )
      return {}
    return {
      messages: [
        ...current.messages,
        {
          id: `record-${record.id}`,
          role: "assistant",
          kind: "call",
          content: "",
          timestamp: record.ended_at,
          call: record,
        },
      ],
    }
  })
}
