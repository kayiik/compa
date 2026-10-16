import { beforeEach, describe, expect, it, vi } from "vitest"

import "@/i18n"
import {
  clearSessionApprovals,
  getChatState,
  patchApproval,
  updateChatStore,
} from "@/store/chat"

import { sendApprovalAnswer } from "./controller"
import { handleWebChatMessage, parseApprovalCreate } from "./protocol"

vi.mock("sonner", () => ({
  toast: { error: vi.fn(), info: vi.fn(), success: vi.fn() },
}))

const SESSION = "s-1"

const CREATE = {
  approval_id: "a1",
  tool: "exec",
  summary: "Run ls -la",
  arguments: '{"command":"ls -la"}',
  expires_at: 1_900_000_000_000,
}

describe("approval frames", () => {
  beforeEach(() => {
    vi.spyOn(console, "error").mockImplementation(() => {})
    vi.spyOn(console, "warn").mockImplementation(() => {})
    updateChatStore({
      messages: [],
      isTyping: false,
      isTurnActive: false,
      approvalsBySession: {},
    })
  })

  it("parses approval.create", () => {
    expect(parseApprovalCreate(CREATE)).toEqual({
      approvalId: "a1",
      tool: "exec",
      summary: "Run ls -la",
      args: '{"command":"ls -la"}',
      expiresAt: 1_900_000_000_000,
    })
  })

  it("ignores a create without an id", () => {
    expect(parseApprovalCreate({ tool: "exec" })).toBeUndefined()
  })

  it("keeps one card when a reconnect sends the same approval again", () => {
    handleWebChatMessage({ type: "approval.create", payload: CREATE }, SESSION)
    handleWebChatMessage({ type: "approval.create", payload: CREATE }, SESSION)
    expect(getChatState().approvalsBySession[SESSION]).toHaveLength(1)
  })

  it("drops the card when the approval is resolved, whatever the outcome", () => {
    for (const outcome of ["answered", "denied", "expired", "ended"]) {
      handleWebChatMessage(
        { type: "approval.create", payload: CREATE },
        SESSION,
      )
      handleWebChatMessage(
        {
          type: "approval.resolved",
          payload: { approval_id: "a1", outcome },
        },
        SESSION,
      )
      expect(getChatState().approvalsBySession[SESSION]).toBeUndefined()
    }
  })

  it("puts a refused answer's error on its card and leaves the turn running", () => {
    handleWebChatMessage({ type: "approval.create", payload: CREATE }, SESSION)
    patchApproval(SESSION, "a1", { requestId: "req-1" })
    updateChatStore({ isTurnActive: true })
    handleWebChatMessage(
      {
        type: "error",
        payload: {
          request_id: "req-1",
          code: "invalid_answer",
          message: "Approve must be true or false",
        },
      },
      SESSION,
    )
    expect(getChatState().approvalsBySession[SESSION]?.[0]?.error).toBe(
      "Approve must be true or false",
    )
    expect(getChatState().isTurnActive).toBe(true)
  })

  it("resets a re-sent approval's request and error", () => {
    handleWebChatMessage({ type: "approval.create", payload: CREATE }, SESSION)
    patchApproval(SESSION, "a1", { requestId: "req-1", error: "boom" })
    handleWebChatMessage({ type: "approval.create", payload: CREATE }, SESSION)
    const approval = getChatState().approvalsBySession[SESSION]?.[0]
    expect(approval?.requestId).toBeUndefined()
    expect(approval?.error).toBeUndefined()
  })

  it("drops the card when the server says the approval is not waiting", () => {
    handleWebChatMessage({ type: "approval.create", payload: CREATE }, SESSION)
    patchApproval(SESSION, "a1", { requestId: "req-1" })
    handleWebChatMessage(
      {
        type: "error",
        payload: {
          request_id: "req-1",
          code: "approval_not_waiting",
          message: "Not waiting",
        },
      },
      SESSION,
    )
    expect(getChatState().approvalsBySession[SESSION]).toBeUndefined()
  })

  it("clears only one session's approvals", () => {
    handleWebChatMessage({ type: "approval.create", payload: CREATE }, SESSION)
    handleWebChatMessage({ type: "approval.create", payload: CREATE }, "s-2")
    clearSessionApprovals(SESSION)
    expect(getChatState().approvalsBySession[SESSION]).toBeUndefined()
    expect(getChatState().approvalsBySession["s-2"]).toHaveLength(1)
  })

  it("keeps the card usable when its answer can't be sent", () => {
    // No socket is open, so the frame cannot leave.
    const session = getChatState().activeSessionId
    handleWebChatMessage({ type: "approval.create", payload: CREATE }, session)
    expect(sendApprovalAnswer("a1", true)).toBe(false)
    const approval = getChatState().approvalsBySession[session]?.[0]
    expect(approval?.requestId).toBeUndefined()
    expect(approval?.error).toBe(
      "Couldn't send. Check the connection and try again.",
    )
  })
})
