import { describe, expect, it } from "vitest"

import { CaptureFrames, type PCMRate, PlaybackQueue } from "./pcm"

describe("capture frames", () => {
  it.each<PCMRate>([16000, 24000])(
    "produces continuous 20 ms frames at %i Hz across arbitrary device blocks",
    (rate) => {
      const input = Float32Array.from(
        { length: 48_000 },
        (_, i) => Math.sin((2 * Math.PI * 1000 * i) / 48_000) * 0.5,
      )
      const whole = new CaptureFrames(48_000, rate).push(input)
      const stream = new CaptureFrames(48_000, rate)
      const split = []
      for (let offset = 0; offset < input.length; offset += 127)
        split.push(...stream.push(input.subarray(offset, offset + 127)))
      expect(split).toHaveLength(50)
      expect(split.every((frame) => frame.pcm.length === rate / 50)).toBe(true)
      expect(split.map((frame) => frame.pcm)).toEqual(
        whole.map((frame) => frame.pcm),
      )
      expect(split[10].level).toBeGreaterThan(0.3)
      expect(split[10].level).toBeLessThan(0.4)
    },
  )

  it("handles a 44.1 kHz device without accumulating block gaps", () => {
    const capture = new CaptureFrames(44_100, 16000)
    const frames = []
    for (let offset = 0; offset < 44_100; offset += 128)
      frames.push(
        ...capture.push(
          new Float32Array(Math.min(128, 44_100 - offset)).fill(0.5),
        ),
      )
    expect(frames).toHaveLength(50)
    expect(frames[10].level).toBeCloseTo(0.5)
  })

  it("attenuates above-band energy when downsampling", () => {
    const rms = (frequency: number) => {
      const frames = new CaptureFrames(48_000, 16000).push(
        Float32Array.from({ length: 48_000 }, (_, i) =>
          Math.sin((2 * Math.PI * frequency * i) / 48_000),
        ),
      )
      return frames[20].level
    }
    expect(rms(12_000)).toBeLessThan(rms(1000) * 0.8)
  })
})

describe("playback queue", () => {
  it("plays packets in order at the output device's sample rate", () => {
    const queue = new PlaybackQueue(16000)
    queue.push(new Int16Array([0, 16384]))
    queue.push(new Int16Array([32767, -32768]))
    const output = new Float32Array(8)
    expect(queue.render(output, 32_000)).toBeGreaterThan(0)
    expect(Array.from(output)).toEqual([
      0,
      0.25,
      0.5,
      0.7499847412109375,
      32767 / 32768,
      -1 / 65536,
      -1,
      -1,
    ])
    const empty = new Float32Array(4).fill(1)
    expect(queue.render(empty, 32_000)).toBe(0)
    expect(Array.from(empty)).toEqual([0, 0, 0, 0])
  })

  it("flushes pending audio and fractional resampling state immediately", () => {
    const queue = new PlaybackQueue(16000)
    queue.push(new Int16Array([32767, 32767]))
    queue.render(new Float32Array(1), 48_000)
    queue.flush()
    const output = new Float32Array(8).fill(1)
    queue.render(output, 48_000)
    expect(Array.from(output)).toEqual(Array(8).fill(0))
    queue.push(new Int16Array([-16384]))
    queue.render(output, 16000)
    expect(output[0]).toBe(-0.5)
    expect(output[1]).toBe(0)
  })

  it("refuses overflow without dropping the audio already queued", () => {
    const queue = new PlaybackQueue(24000, 2)
    expect(queue.push(new Int16Array([100, 200]))).toBe(true)
    expect(queue.push(new Int16Array([300]))).toBe(false)
    const output = new Float32Array(2)
    queue.render(output, 24000)
    expect(Array.from(output)).toEqual([100 / 32768, 200 / 32768])
    expect(queue.push(new Int16Array([300]))).toBe(true)
  })
})
