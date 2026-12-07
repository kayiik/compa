import { openCapture } from "./audio-io"
import { encodePCM16Wav } from "./wav"

const RATE = 16000

export interface WavRecorderController {
  stop: () => Promise<Blob>
  cancel: () => void
  getVolume: () => number
  getAudioLevel: () => number
  hasSpeech: () => boolean
}

/** WAV messages and dictation share the worklet used by hands-free and calls. */
export async function startWavRecording(
  options: { maxDurationSeconds?: number } = {},
): Promise<WavRecorderController> {
  const frames: Int16Array[] = []
  let samples = 0
  let speechSamples = 0
  let ended = false
  const maximum =
    options.maxDurationSeconds === undefined
      ? Infinity
      : Math.floor(options.maxDurationSeconds * RATE)
  const capture = await openCapture({
    rate: RATE,
    onFrame(pcm) {
      if (ended || samples >= maximum) return
      const frame = pcm.subarray(0, Math.min(pcm.length, maximum - samples))
      frames.push(frame)
      samples += frame.length
      let squareSum = 0
      for (const sample of frame) squareSum += (sample / 32768) ** 2
      if (squareSum / frame.length >= 0.01 ** 2) speechSamples += frame.length
    },
  })
  return {
    async stop() {
      if (ended) throw new Error("The recording has ended")
      ended = true
      capture.dispose()
      const wav = encodePCM16Wav(frames, RATE)
      frames.length = 0
      return wav
    },
    cancel() {
      if (ended) return
      ended = true
      capture.dispose()
      frames.length = 0
    },
    getVolume: () => Math.min(100, Math.round(capture.level() * 400)),
    getAudioLevel: capture.level,
    hasSpeech: () => speechSamples >= RATE / 4,
  }
}
