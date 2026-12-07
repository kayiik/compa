import { beforeEach, expect, it } from "vitest"

import { mergeReconnectedHistory } from "@/features/chat/history"
import { getChatState, updateChatStore } from "@/store/chat"

import { appendCallRecord, appendCallRequest } from "./chat-sync"
import { shouldStartHandsFree } from "./fallback"
import { initialCall } from "./store"

beforeEach(() => updateChatStore({ activeSessionId: "a", messages: [] }))
it("adds each accepted revision once and drops callbacks for another chat", () => {
  const task = {
    task_id: "t1",
    request: "Thursday",
    revision: 2,
    status: "steered" as const,
  }
  appendCallRequest("a", "call-a", task)
  appendCallRequest("a", "call-a", task)
  appendCallRequest("b", "call-b", task)
  expect(getChatState().messages).toHaveLength(1)
  expect(getChatState().messages[0].content).toBe("Thursday")
})
it("keeps a finished call once across live/history reconciliation", () => {
  const state = {
    ...initialCall("a"),
    callId: "call-a",
    startedAt: 1000,
    ended: {
      reason: "owner",
      duration_s: 60,
      usage_s: 0,
      confirmed: true,
      fallback: "none" as const,
    },
  }
  appendCallRecord("a", state)
  appendCallRecord("a", state)
  const messages = getChatState().messages
  expect(messages).toHaveLength(1)
  expect(messages[0]).toMatchObject({
    role: "assistant",
    kind: "call",
    call: { id: "call-a" },
  })
  expect(
    mergeReconnectedHistory(messages, [{ ...messages[0], timestamp: 2000 }]),
  ).toHaveLength(1)
})
it("falls back only for configured provider failures in the same available chat", () => {
  const state = {
    ...initialCall("a"),
    ended: {
      reason: "network",
      error_code: "network",
      duration_s: 2,
      usage_s: 0,
      confirmed: false,
      fallback: "hands_free" as const,
    },
  }
  expect(shouldStartHandsFree("a", "a", state, true, true)).toBe(true)
  expect(
    shouldStartHandsFree("a", "a", { ...state, muted: true }, true, true),
  ).toBe(false)
  expect(shouldStartHandsFree("a", "b", state, true, true)).toBe(false)
  expect(shouldStartHandsFree("a", "a", state, false, true)).toBe(false)
  expect(shouldStartHandsFree("a", "a", state, true, false)).toBe(false)
  expect(
    shouldStartHandsFree(
      "a",
      "a",
      {
        ...state,
        ended: { ...state.ended, reason: "owner", error_code: undefined },
      },
      true,
      true,
    ),
  ).toBe(false)
})
