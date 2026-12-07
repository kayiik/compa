import { act, renderHook, waitFor } from "@testing-library/react"
import { beforeEach, expect, it, vi } from "vitest"

import type { ChatMessage } from "@/store/chat"

import { type CaptureOptions, openCapture } from "./audio-io/audio-io"
import { useHandsFree } from "./use-hands-free"
import { transcribeAudioBlob } from "./voice-client"

vi.mock("./audio-io/audio-io", () => ({ openCapture: vi.fn() }))
vi.mock("./voice-client", async (original) => ({
  ...(await original<typeof import("./voice-client")>()),
  transcribeAudioBlob: vi.fn(),
}))

beforeEach(() =>
  vi.mocked(transcribeAudioBlob).mockResolvedValue("heard words"),
)

it("connects streamed messages to speech without reading placeholders", async () => {
  let capture!: CaptureOptions
  const dispose = vi.fn()
  vi.mocked(openCapture).mockImplementation(async (options) => {
    capture = options
    return { dispose, level: () => 0 }
  })
  const speak = vi.fn(() => new Promise<void>(() => {}))
  const send = vi.fn().mockResolvedValue(true)
  const stopTask = vi.fn(() => true)
  const base = {
    sessionId: "s1",
    send,
    stopTask,
    speak,
    playbackLevel: () => 0,
    onError: vi.fn(),
  }
  const { result, rerender, unmount } = renderHook(
    (state: { messages: ChatMessage[]; turnActive: boolean }) =>
      useHandsFree({ ...base, ...state }),
    { initialProps: { messages: [] as ChatMessage[], turnActive: false } },
  )
  await act(async () => {
    await result.current.start()
  })
  await act(async () => {
    for (let i = 0; i < 13; i++)
      capture.onFrame(new Int16Array(320).fill(10000))
    for (let i = 0; i < 41; i++) capture.onFrame(new Int16Array(320))
  })
  await waitFor(() => expect(send).toHaveBeenCalledTimes(1))
  const user: ChatMessage = {
    id: "u1",
    role: "user",
    content: "heard words",
    timestamp: 1,
  }
  rerender({
    messages: [
      user,
      {
        id: "a1",
        role: "assistant",
        content: "Thinking...",
        placeholder: true,
        timestamp: 2,
      },
    ],
    turnActive: true,
  })
  expect(speak).not.toHaveBeenCalled()
  rerender({
    messages: [
      user,
      {
        id: "a1",
        role: "assistant",
        content: "First sentence. Still streaming",
        timestamp: 2,
      },
    ],
    turnActive: true,
  })
  await waitFor(() =>
    expect(speak).toHaveBeenCalledWith(
      "First sentence.",
      expect.any(AbortSignal),
    ),
  )
  act(() => result.current.end())
  expect(stopTask).toHaveBeenCalledWith("s1")
  unmount()
  expect(dispose).toHaveBeenCalledTimes(1)
})
