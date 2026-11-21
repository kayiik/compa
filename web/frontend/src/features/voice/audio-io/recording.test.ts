import { beforeEach, describe, expect, it, vi } from "vitest"

import { type CaptureOptions, openCapture } from "./audio-io"
import { startWavRecording } from "./recording"
import { encodePCM16Wav } from "./wav"

vi.mock("./audio-io", () => ({ openCapture: vi.fn() }))

describe("shared worklet recording", () => {
  let capture: CaptureOptions
  const dispose = vi.fn()
  beforeEach(() => {
    dispose.mockReset()
    vi.mocked(openCapture).mockImplementation(async (options) => {
      capture = options
      return { dispose, level: () => 0.1 }
    })
  })

  it("caps actual samples, then disposes capture when making the WAV", async () => {
    const recorder = await startWavRecording({ maxDurationSeconds: 0.01 })
    capture.onFrame(new Int16Array(320).fill(8192))
    capture.onFrame(new Int16Array(320).fill(8192))
    expect(capture.rate).toBe(16000)
    expect((await recorder.stop()).size).toBe(44 + 160 * 2)
    expect(dispose).toHaveBeenCalledTimes(1)
    recorder.cancel()
    expect(dispose).toHaveBeenCalledTimes(1)
  })

  it("shares signal level and speech detection and discards canceled audio", async () => {
    const recorder = await startWavRecording()
    for (let i = 0; i < 13; i++) capture.onFrame(new Int16Array(320).fill(8192))
    expect(recorder.hasSpeech()).toBe(true)
    expect(recorder.getAudioLevel()).toBe(0.1)
    recorder.cancel()
    await expect(recorder.stop()).rejects.toThrow("ended")
    expect(dispose).toHaveBeenCalledTimes(1)
  })
})

it("encodes the requested PCM rate and preserves signed samples in a valid WAV", async () => {
  const pcm = new Int16Array(16000)
  pcm[0] = -12345
  const wav = encodePCM16Wav([pcm], 16000)
  const data = await new Promise<ArrayBuffer>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as ArrayBuffer)
    reader.onerror = () => reject(reader.error)
    reader.readAsArrayBuffer(wav)
  })
  const view = new DataView(data)
  expect(wav.type).toBe("audio/wav")
  expect(wav.size).toBe(32044)
  expect(view.getUint32(24, true)).toBe(16000)
  expect(view.getUint16(22, true)).toBe(1)
  expect(view.getUint16(34, true)).toBe(16)
  expect(view.getUint32(40, true)).toBe(32000)
  expect(view.getInt16(44, true)).toBe(-12345)
})
