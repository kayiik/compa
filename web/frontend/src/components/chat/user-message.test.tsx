import { render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import "@/i18n"

import { UserMessage } from "./user-message"

describe("UserMessage", () => {
  it("keeps the copy button beside the bubble, not over its text", () => {
    render(<UserMessage content="A message long enough to reach the edge" />)
    const text = screen.getByText("A message long enough to reach the edge")
    const copy = screen.getByRole("button", { name: "Copy message" })
    expect(text.contains(copy)).toBe(false)
    expect(copy.className).not.toMatch(/\babsolute\b/)
  })

  it("labels an automation-originated user message", () => {
    render(
      <UserMessage
        content="Generate the nightly report"
        origin="automation:nightly report"
      />,
    )
    expect(screen.getByText("Automation · nightly report")).toBeInTheDocument()
  })

  it("shows a hands-free transcript as text without an empty audio player", () => {
    render(
      <UserMessage
        content="[voice: heard words]"
        voice={{ url: "", durationMs: 0, transcript: "heard words" }}
      />,
    )
    expect(screen.getByText("heard words")).toBeInTheDocument()
    expect(
      screen.queryByLabelText("Voice message audio"),
    ).not.toBeInTheDocument()
  })

  it("keeps the audio playable while its transcript is pending or failed", () => {
    const voice = { url: "/web/media/recording", durationMs: 1000 }
    const { rerender } = render(<UserMessage content="" voice={voice} />)
    expect(screen.getByLabelText("Voice message audio")).toHaveAttribute(
      "controls",
    )
    expect(screen.getByRole("status")).toHaveTextContent("Transcribing…")
    rerender(
      <UserMessage
        content="[voice: hello]"
        voice={{ ...voice, transcript: "hello" }}
      />,
    )
    expect(screen.getByRole("status")).toHaveTextContent("hello")
    expect(screen.queryByText("[voice: hello]")).not.toBeInTheDocument()
    rerender(
      <UserMessage content="[voice]" voice={{ ...voice, error: "failed" }} />,
    )
    expect(screen.getByRole("status")).toHaveTextContent(
      "Couldn't transcribe this recording",
    )
    expect(screen.getByLabelText("Voice message audio")).toHaveAttribute(
      "src",
      voice.url,
    )
  })
})
