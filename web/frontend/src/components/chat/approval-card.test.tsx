import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import "@/i18n"
import type { PendingApproval } from "@/store/chat"

import { ApprovalCard } from "./approval-card"

const APPROVAL: PendingApproval = {
  approvalId: "a1",
  tool: "exec",
  summary: "Run ls -la",
  args: '{"command":"ls -la"}',
  expiresAt: Date.now() + 60_000,
}

function renderCard(approval: PendingApproval = APPROVAL) {
  const onApprove = vi.fn()
  const onDeny = vi.fn()
  render(
    <ApprovalCard approval={approval} onApprove={onApprove} onDeny={onDeny} />,
  )
  return { onApprove, onDeny }
}

describe("ApprovalCard", () => {
  it("shows the tool as the title and the summary", () => {
    renderCard()
    expect(
      screen.getByRole("region", { name: "exec needs approval" }),
    ).toBeInTheDocument()
    expect(screen.getByText("Run ls -la")).toBeInTheDocument()
  })

  it("keeps the arguments behind a collapsed disclosure", () => {
    renderCard()
    expect(screen.getByText("Details")).toBeInTheDocument()
    const args = screen.getByText('{"command":"ls -la"}')
    expect(args.closest("details")).not.toHaveAttribute("open")
    expect(args.tagName).toBe("PRE")
  })

  it("hides the disclosure when there are no arguments", () => {
    renderCard({ ...APPROVAL, args: "  " })
    expect(screen.queryByText("Details")).toBeNull()
  })

  it("sends approve and deny through their callbacks", () => {
    const { onApprove, onDeny } = renderCard()
    fireEvent.click(screen.getByRole("button", { name: "Approve" }))
    expect(onApprove).toHaveBeenCalledWith("a1")
    expect(onDeny).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Deny" }))
    expect(onDeny).toHaveBeenCalledWith("a1")
  })

  it("ignores Escape and keeps the buttons keyboard reachable", () => {
    const { onDeny } = renderCard()
    const approve = screen.getByRole("button", { name: "Approve" })
    approve.focus()
    expect(document.activeElement).toBe(approve)
    fireEvent.keyDown(approve, { key: "Escape" })
    expect(onDeny).not.toHaveBeenCalled()
    const deny = screen.getByRole("button", { name: "Deny" })
    deny.focus()
    expect(document.activeElement).toBe(deny)
  })

  it("waits for approval.resolved once sent and not refused", () => {
    renderCard({ ...APPROVAL, requestId: "r1" })
    expect(screen.getByRole("button", { name: "Approve" })).toBeDisabled()
    expect(screen.getByRole("button", { name: "Deny" })).toBeDisabled()
    expect(screen.getByRole("status")).toHaveTextContent("Sending…")
  })

  it("shows a refused answer's error and lets the person try again", () => {
    renderCard({ ...APPROVAL, requestId: "r1", error: "No longer waiting" })
    expect(screen.getByRole("alert")).toHaveTextContent("No longer waiting")
    expect(screen.getByRole("button", { name: "Approve" })).toBeEnabled()
    expect(screen.getByRole("button", { name: "Deny" })).toBeEnabled()
  })

  it("does not disable the card on the client clock", () => {
    renderCard({ ...APPROVAL, expiresAt: Date.now() - 1 })
    expect(screen.getByRole("button", { name: "Approve" })).toBeEnabled()
    expect(screen.getByRole("button", { name: "Deny" })).toBeEnabled()
  })
})
