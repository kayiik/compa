import captureURL from "./capture-worklet.js?worker&url"
import type { PCMRate } from "./pcm"
import playbackURL from "./playback-worklet.js?worker&url"

export interface CaptureOptions {
  rate: PCMRate
  onFrame: (pcm: Int16Array) => void
  onLevel?: (level: number) => void
}

export interface AudioCapture {
  dispose: () => void
  level: () => number
  setMuted?: (muted: boolean) => void
}

export function createAudioContext(): AudioContext {
  const Constructor =
    window.AudioContext ||
    (window as Window & { webkitAudioContext?: typeof AudioContext })
      .webkitAudioContext
  if (!Constructor)
    throw new Error("Web Audio is not supported by this browser")
  return new Constructor()
}

/** Owns one microphone and its worklet. Disposal is safe to call twice. */
export async function openCapture({
  rate,
  onFrame,
  onLevel,
}: CaptureOptions): Promise<AudioCapture> {
  if (!navigator.mediaDevices?.getUserMedia)
    throw new Error(
      "Microphone access needs localhost or HTTPS and browser permission",
    )
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: {
      channelCount: 1,
      echoCancellation: true,
      noiseSuppression: true,
      autoGainControl: true,
    },
  })
  let ctx: AudioContext | undefined
  try {
    ctx = createAudioContext()
    if (!ctx.audioWorklet)
      throw new Error("AudioWorklet is not supported by this browser")
    await ctx.audioWorklet.addModule(captureURL)
    const source = ctx.createMediaStreamSource(stream)
    const worklet = new AudioWorkletNode(ctx, "compa-capture", {
      channelCount: 1,
      channelCountMode: "explicit",
      numberOfInputs: 1,
      numberOfOutputs: 1,
      outputChannelCount: [1],
      processorOptions: { rate },
    })
    const silence = ctx.createGain()
    silence.gain.value = 0
    let level = 0
    let disposed = false
    const dispose = () => {
      if (disposed) return
      disposed = true
      level = 0
      worklet.port.onmessage = null
      source.disconnect()
      worklet.disconnect()
      silence.disconnect()
      stream.getTracks().forEach((track) => track.stop())
      void ctx!.close().catch(() => {})
    }
    worklet.port.onmessage = ({ data }) => {
      if (disposed || !(data.pcm instanceof ArrayBuffer)) return
      level = Number.isFinite(data.level)
        ? Math.max(0, Math.min(1, data.level))
        : 0
      onLevel?.(level)
      onFrame(new Int16Array(data.pcm))
    }
    source.connect(worklet)
    worklet.connect(silence)
    silence.connect(ctx.destination)
    await ctx.resume()
    return {
      dispose,
      level: () => level,
      setMuted(muted: boolean) {
        if (disposed) return
        if (muted) level = 0
        stream.getTracks().forEach((track) => {
          track.enabled = !muted
        })
      },
    }
  } catch (error) {
    stream.getTracks().forEach((track) => track.stop())
    if (ctx) void ctx.close().catch(() => {})
    throw error
  }
}

export async function openPlayback({
  rate,
  onError,
  maxQueuedSeconds = 30,
}: {
  rate: PCMRate
  onError?: (error: Error) => void
  maxQueuedSeconds?: number
}) {
  const ctx = createAudioContext()
  try {
    if (!ctx.audioWorklet)
      throw new Error("AudioWorklet is not supported by this browser")
    await ctx.audioWorklet.addModule(playbackURL)
    const worklet = new AudioWorkletNode(ctx, "compa-playback", {
      numberOfInputs: 0,
      numberOfOutputs: 1,
      outputChannelCount: [1],
      processorOptions: {
        rate,
        maxSamples: Math.floor(rate * maxQueuedSeconds),
      },
    })
    let level = 0
    let disposed = false
    worklet.port.onmessage = ({ data }) => {
      if (disposed) return
      if (data.error) {
        level = 0
        onError?.(new Error("The audio playback buffer overflowed"))
      } else if (Number.isFinite(data.level)) level = data.level
    }
    worklet.connect(ctx.destination)
    await ctx.resume()
    return {
      push(pcm: Int16Array) {
        if (disposed) return
        const copy = pcm.slice()
        worklet.port.postMessage({ pcm: copy.buffer }, [copy.buffer])
      },
      flush() {
        level = 0
        if (!disposed) worklet.port.postMessage({ type: "flush" })
      },
      level: () => level,
      dispose() {
        if (disposed) return
        disposed = true
        level = 0
        worklet.port.onmessage = null
        worklet.disconnect()
        void ctx.close().catch(() => {})
      },
    }
  } catch (error) {
    void ctx.close().catch(() => {})
    throw error
  }
}
