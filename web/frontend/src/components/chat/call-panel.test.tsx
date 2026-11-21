import { fireEvent, render, screen, within } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { type CallSnapshot, initialCall } from "@/features/call/store"
import "@/i18n"

import { CallPanel } from "./call-panel"

const listening: CallSnapshot = {
  ...initialCall("a"),
  phase: "listening",
  callId: "c1",
  startedAt: Date.now(),
  captions: [
    { speaker: "owner", text: "Read the plan", start_ms: 0, end_ms: 100 },
    { speaker: "assistant", text: "Checking it", start_ms: 100, end_ms: 200 },
  ],
  tasks: [
    { task_id: "t1", request: "Read the plan", revision: 1, status: "running" },
  ],
}
function panel(state = listening) {
  const callbacks = { onMute: vi.fn(), onStopTask: vi.fn(), onEnd: vi.fn() }
  render(<CallPanel state={state} {...callbacks} />)
  return callbacks
}

describe("call panel", () => {
  it("labels captions, duration and actual task status", () => {
    panel()
    expect(
      screen.getByRole("log", { name: "Live call captions" }),
    ).toHaveAttribute("aria-live", "polite")
    expect(screen.getByText("Checking it")).toBeInTheDocument()
    expect(screen.getByRole("list", { name: "Call tasks" })).toHaveTextContent(
      "Running",
    )
    expect(screen.getByLabelText(/Call duration/)).toHaveTextContent("0:00")
  })
  it("supports mute and End shortcuts without stealing typing or button activation", () => {
    const callbacks = panel()
    fireEvent.keyDown(window, { code: "Space", key: " " })
    expect(callbacks.onMute).toHaveBeenCalledWith(true)
    fireEvent.keyDown(window, { code: "Space", key: " ", repeat: true })
    expect(callbacks.onMute).toHaveBeenCalledTimes(1)
    const input = document.createElement("textarea")
    document.body.append(input)
    fireEvent.keyDown(input, { code: "Space", key: " " })
    expect(callbacks.onMute).toHaveBeenCalledTimes(1)
    input.remove()
    fireEvent.keyDown(window, { key: "Escape" })
    expect(callbacks.onEnd).toHaveBeenCalledOnce()
  })
  it("requires confirmation for stopping a task and preserves the call", () => {
    const callbacks = panel()
    fireEvent.click(screen.getByRole("button", { name: "Stop task" }))
    const confirmation = screen.getByRole("alertdialog")
    expect(callbacks.onStopTask).not.toHaveBeenCalled()
    fireEvent.click(
      within(confirmation).getByRole("button", { name: "Stop task" }),
    )
    expect(callbacks.onStopTask).toHaveBeenCalledWith("t1")
    expect(callbacks.onEnd).not.toHaveBeenCalled()
  })
  it("shows pending Stop truthfully and leaves End available", () => {
    panel({
      ...listening,
      tasks: [{ ...listening.tasks[0], stop_requested: true }],
    })
    expect(screen.getByRole("button", { name: "Stopping…" })).toBeDisabled()
    expect(screen.getByRole("button", { name: "End call" })).toBeEnabled()
  })
})
