import { beforeEach, describe, expect, it, vi } from "vitest"

import { getChatState, updateChatStore } from "@/store/chat"

import { mergeReconnectedHistory } from "./history"
import { handleWebChatMessage } from "./protocol"

vi.mock("sonner", () => ({ toast: { error: vi.fn() } }))

describe("recorded voice frames", () => {
  beforeEach(() => {
    handleWebChatMessage({ type: "turn.end" }, "s1")
    updateChatStore({
      messages: [
        {
          id: "v1",
          role: "user",
          content: "",
          timestamp: 1,
          voice: { url: "data:audio/wav;base64,x", durationMs: 1000 },
        },
      ],
      isTurnActive: true,
      isTyping: true,
    })
  })

  it("updates the original bubble and replaces its temporary audio URL", () => {
    handleWebChatMessage(
      {
        type: "message.transcript",
        session_id: "s1",
        payload: { message_id: "v1", text: "hello", url: "/web/media/voice-1" },
      },
      "s1",
    )
    expect(getChatState().messages).toHaveLength(1)
    expect(getChatState().messages[0].voice).toEqual({
      url: "/web/media/voice-1",
      durationMs: 1000,
      transcript: "hello",
      error: undefined,
    })
    expect(getChatState().isTurnActive).toBe(true)
  })

  it("keeps failed recordings without starting a turn or erasing another turn's state", () => {
    handleWebChatMessage(
      {
        type: "message.transcript",
        payload: { message_id: "v1", error: "no_speech" },
      },
      "s1",
    )
    expect(getChatState().messages[0].voice?.error).toBe("no_speech")
    expect(getChatState().isTurnActive).toBe(false)
    handleWebChatMessage({ type: "turn.start" }, "s1")
    handleWebChatMessage(
      {
        type: "message.transcript",
        payload: { message_id: "v1", error: "failed" },
      },
      "s1",
    )
    expect(getChatState().isTurnActive).toBe(true)
  })

  it("ignores another session, unknown messages and malformed outcomes", () => {
    for (const frame of [
      {
        type: "message.transcript",
        session_id: "other",
        payload: { message_id: "v1", text: "wrong" },
      },
      {
        type: "message.transcript",
        payload: { message_id: "missing", error: "failed" },
      },
      {
        type: "message.transcript",
        payload: { message_id: "v1", text: "", error: "invalid" },
      },
    ])
      handleWebChatMessage(frame, "s1")
    expect(getChatState().messages[0].voice?.transcript).toBeUndefined()
    expect(getChatState().isTurnActive).toBe(true)
  })

  it("uses recording IDs to reconcile a transcript missed while disconnected", () => {
    const current = getChatState().messages
    const saved = [
      {
        ...current[0],
        content: "[voice: hello]",
        voice: {
          url: "/web/media/voice-1",
          durationMs: 1000,
          transcript: "hello",
        },
      },
    ]
    expect(mergeReconnectedHistory(saved, current)).toEqual(saved)
  })
})
