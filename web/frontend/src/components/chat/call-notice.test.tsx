import { fireEvent, render, screen } from "@testing-library/react"
import { expect, it, vi } from "vitest"

import { initialCall } from "@/features/call/store"
import "@/i18n"

import { CallNotice } from "./call-notice"

it("keeps a failed-start cause and recovery visible without a call ID", () => {
  const dismiss = vi.fn()
  render(
    <CallNotice
      state={{
        ...initialCall("a"),
        phase: "ended",
        ended: {
          reason: "microphone",
          error_code: "microphone",
          duration_s: 0,
          usage_s: 0,
          confirmed: false,
          fallback: "none",
        },
      }}
      onDismiss={dismiss}
    />,
  )
  expect(screen.getByRole("alert")).toHaveTextContent(
    "Microphone access failed",
  )
  fireEvent.click(screen.getByRole("button", { name: "Dismiss" }))
  expect(dismiss).toHaveBeenCalledOnce()
})

it("requires explicit microphone intent before starting a muted fallback", () => {
  const fallback = vi.fn()
  render(
    <CallNotice
      state={{
        ...initialCall("a"),
        phase: "ended",
        muted: true,
        ended: {
          reason: "network",
          error_code: "network",
          duration_s: 1,
          usage_s: 0,
          confirmed: false,
          fallback: "hands_free",
        },
      }}
      onDismiss={vi.fn()}
      onFallback={fallback}
    />,
  )
  expect(screen.getByRole("alert")).toHaveTextContent(
    "microphone remains muted",
  )
  expect(fallback).not.toHaveBeenCalled()
  fireEvent.click(
    screen.getByRole("button", { name: "Unmute and start hands-free" }),
  )
  expect(fallback).toHaveBeenCalledOnce()
})
