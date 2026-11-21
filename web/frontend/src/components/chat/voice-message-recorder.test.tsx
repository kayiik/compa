import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { startWavRecording } from "@/features/voice/audio-io/recording"
import "@/i18n"

import { VoiceMessageRecorder } from "./voice-message-recorder"

vi.mock("@/features/voice/audio-io/recording", () => ({
  startWavRecording: vi.fn(),
}))

describe("record and send", () => {
  const stop = vi.fn()
  const cancel = vi.fn()
  beforeEach(() => {
    class RecordingURL extends URL {
      static createObjectURL = vi.fn(() => "blob:recording")
      static revokeObjectURL = vi.fn()
    }
    vi.stubGlobal("URL", RecordingURL)
    stop
      .mockReset()
      .mockResolvedValue(
        new Blob([new Uint8Array(32044)], { type: "audio/wav" }),
      )
    cancel.mockReset()
    vi.mocked(startWavRecording).mockResolvedValue({
      stop,
      cancel,
      hasSpeech: () => true,
      getVolume: () => 0,
      getAudioLevel: () => 0,
    })
  })
  afterEach(() => {
    cleanup()
    vi.useRealTimers()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  function mount(onSend = vi.fn().mockResolvedValue(true)) {
    const panel = document.createElement("div")
    document.body.appendChild(panel)
    const view = render(
      <VoiceMessageRecorder
        disabled={false}
        onStart={vi.fn()}
        onRecordingChange={vi.fn()}
        onSend={onSend}
        panel={panel}
      />,
    )
    return { ...view, onSend, panel }
  }

  it("records for review and sends audio only after explicit confirmation", async () => {
    const { onSend, panel } = mount()
    fireEvent.click(
      screen.getByRole("button", { name: "Record voice message" }),
    )
    await screen.findByRole("button", { name: "Stop and review" })
    expect(startWavRecording).toHaveBeenCalledWith({ maxDurationSeconds: 262 })
    fireEvent.click(screen.getByRole("button", { name: "Stop and review" }))
    await screen.findByRole("button", { name: "Send recording" })
    expect(onSend).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Send recording" }))
    await waitFor(() =>
      expect(onSend).toHaveBeenCalledWith({
        dataUrl: expect.stringMatching(/^data:audio\/wav;base64,/),
        durationMs: 1000,
      }),
    )
    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "Send recording" }),
      ).not.toBeInTheDocument(),
    )
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:recording")
    panel.remove()
  })

  it("keeps a draft after a failed send and releases it on cancel", async () => {
    const { panel } = mount(vi.fn().mockResolvedValue(false))
    fireEvent.click(
      screen.getByRole("button", { name: "Record voice message" }),
    )
    await screen.findByRole("button", { name: "Stop and review" })
    fireEvent.click(screen.getByRole("button", { name: "Stop and review" }))
    fireEvent.click(
      await screen.findByRole("button", { name: "Send recording" }),
    )
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Your recording is kept here",
    )
    expect(screen.getByLabelText("Voice message audio")).toHaveAttribute(
      "src",
      "blob:recording",
    )
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }))
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:recording")
    panel.remove()
  })

  it("stops at the recording cap without automatically sending", async () => {
    vi.useFakeTimers()
    const { onSend, panel, unmount } = mount()
    await act(async () =>
      fireEvent.click(
        screen.getByRole("button", { name: "Record voice message" }),
      ),
    )
    await act(async () => vi.advanceTimersByTime(262_000))
    expect(stop).toHaveBeenCalled()
    expect(onSend).not.toHaveBeenCalled()
    expect(
      screen.getByRole("button", { name: "Send recording" }),
    ).toBeInTheDocument()
    unmount()
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:recording")
    panel.remove()
  })
})
