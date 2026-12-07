import { act, cleanup, renderHook, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { useVoicePlayer } from "./use-voice-player"
import { synthesizeSpeech } from "./voice-client"

vi.mock("./voice-client", () => ({ synthesizeSpeech: vi.fn() }))

class TestAudio {
  static instances: TestAudio[] = []
  currentTime = 0
  onended: (() => void) | null = null
  onerror: (() => void) | null = null
  play = vi.fn().mockResolvedValue(undefined)
  pause = vi.fn()
  constructor() {
    TestAudio.instances.push(this)
  }
}

describe("speech playback cancellation", () => {
  beforeEach(() => {
    TestAudio.instances = []
    class TestURL extends URL {
      static revokeObjectURL = vi.fn()
    }
    vi.stubGlobal("URL", TestURL)
    vi.stubGlobal("Audio", TestAudio)
    vi.mocked(synthesizeSpeech).mockReset()
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it("stops playback and releases its audio URL", async () => {
    vi.mocked(synthesizeSpeech).mockResolvedValue("blob:reply")
    const { result } = renderHook(() => useVoicePlayer())
    let speaking!: Promise<void>
    act(() => {
      speaking = result.current.speakText("hello")
    })
    await waitFor(() => expect(TestAudio.instances).toHaveLength(1))
    await act(async () => {
      result.current.stopSpeaking()
      await speaking
    })
    expect(TestAudio.instances[0].pause).toHaveBeenCalledTimes(1)
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:reply")
    expect(result.current.isPlaying).toBe(false)
  })

  it("cancels pending synthesis without playing a late result", async () => {
    let finish!: (url: string) => void
    let signal!: AbortSignal
    vi.mocked(synthesizeSpeech).mockImplementation((text, received) => {
      expect(text).toBe("hello")
      signal = received!
      return new Promise((resolve) => {
        finish = resolve
      })
    })
    const { result } = renderHook(() => useVoicePlayer())
    let speaking!: Promise<void>
    act(() => {
      speaking = result.current.speakText("hello")
    })
    act(() => result.current.stopSpeaking())
    expect(signal.aborted).toBe(true)
    await act(async () => {
      finish("blob:late")
      await speaking
    })
    expect(TestAudio.instances).toHaveLength(0)
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:late")
  })

  it("fences pending synthesis on unmount", async () => {
    let finish!: (url: string) => void
    vi.mocked(synthesizeSpeech).mockImplementation(
      () =>
        new Promise((resolve) => {
          finish = resolve
        }),
    )
    const { result, unmount } = renderHook(() => useVoicePlayer())
    let speaking!: Promise<void>
    act(() => {
      speaking = result.current.speakText("hello")
    })
    unmount()
    finish("blob:unmounted")
    await speaking
    expect(TestAudio.instances).toHaveLength(0)
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:unmounted")
  })

  it("meters actual output for the adaptive threshold and closes the meter on unmount", async () => {
    const disconnect = vi.fn()
    const close = vi.fn().mockResolvedValue(undefined)
    class MeterContext {
      destination = {}
      createAnalyser = () => ({
        fftSize: 512,
        connect: vi.fn(),
        getFloatTimeDomainData: (data: Float32Array) => data.fill(0.25),
      })
      createMediaElementSource = () => ({ connect: vi.fn(), disconnect })
      resume = vi.fn().mockResolvedValue(undefined)
      close = close
    }
    vi.stubGlobal("AudioContext", MeterContext)
    vi.mocked(synthesizeSpeech).mockResolvedValue("blob:metered")
    const { result, unmount } = renderHook(() => useVoicePlayer())
    await act(async () => {
      await result.current.prepareMeter()
    })
    let speaking!: Promise<void>
    act(() => {
      speaking = result.current.speakText("hello")
    })
    await waitFor(() => expect(TestAudio.instances).toHaveLength(1))
    expect(result.current.playbackLevel()).toBeCloseTo(0.25)
    await act(async () => {
      result.current.stopSpeaking()
      await speaking
    })
    expect(result.current.playbackLevel()).toBe(0)
    expect(disconnect).toHaveBeenCalledTimes(1)
    unmount()
    expect(close).toHaveBeenCalledTimes(1)
  })
})
