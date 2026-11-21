import { fireEvent, render, screen } from "@testing-library/react"
import { expect, it } from "vitest"

import type { CallRecord } from "@/features/call/protocol"
import "@/i18n"

import { CallRecordItem } from "./call-record"

it("keeps the recorded call collapsed and expands speaker-labelled captions", () => {
  const record: CallRecord = {
    id: "call-1",
    session_id: "a",
    started_at: "2026-10-16T12:00:00Z",
    ended_at: "2026-10-16T12:01:00Z",
    duration_s: 60,
    usage_s: 0,
    confirmed: true,
    reason: "owner",
    provider: "google",
    model: "gemini",
    captions: [
      { speaker: "owner", text: "Read the plan", start_ms: 0, end_ms: 100 },
      { speaker: "assistant", text: "It is ready", start_ms: 100, end_ms: 200 },
    ],
    task_ids: ["d1"],
  }
  render(<CallRecordItem record={record} />)
  const summary = screen.getByText("Call · 1:00")
  const details = summary.closest("details")!
  expect(details).not.toHaveAttribute("open")
  fireEvent.click(summary)
  expect(screen.getByLabelText("Call transcript")).toHaveTextContent(
    "Read the plan",
  )
  expect(screen.getByText("It is ready")).toBeInTheDocument()
})
