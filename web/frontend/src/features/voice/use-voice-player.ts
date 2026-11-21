import { useEffect, useRef, useState } from "react"

import { createAudioContext } from "./audio-io/audio-io"
import { synthesizeSpeech } from "./voice-client"

export function useVoicePlayer() {
  const [isPlaying, setIsPlaying] = useState(false)
  const audioRef = useRef<HTMLAudioElement | null>(null)
  const audioURLRef = useRef<string | null>(null)
  const settleRef = useRef<(() => void) | null>(null)
  const generationRef = useRef(0)
  const synthesisAbortRef = useRef<AbortController | null>(null)
  const meterContextRef = useRef<AudioContext | null>(null)
  const meterRef = useRef<AnalyserNode | null>(null)
  const meterSourceRef = useRef<MediaElementAudioSourceNode | null>(null)
  const meterSamplesRef = useRef(new Float32Array(512))

  // Called from the hands-free start gesture, before asynchronous TTS, so
  // browser autoplay policy does not suspend the playback meter's context.
  const prepareMeter = async () => {
    if (!meterContextRef.current) {
      const ctx = createAudioContext()
      const analyser = ctx.createAnalyser()
      analyser.fftSize = 512
      analyser.connect(ctx.destination)
      meterContextRef.current = ctx
      meterRef.current = analyser
    }
    await meterContextRef.current.resume()
  }

  const playbackLevel = () => {
    if (!audioRef.current || !meterRef.current) return 0
    const samples = meterSamplesRef.current
    meterRef.current.getFloatTimeDomainData(samples)
    let squares = 0
    for (const sample of samples) squares += sample * sample
    return Math.sqrt(squares / samples.length)
  }

  const cleanup = (generation = generationRef.current) => {
    if (generation !== generationRef.current) return
    if (audioURLRef.current) URL.revokeObjectURL(audioURLRef.current)
    audioURLRef.current = null
    audioRef.current = null
    meterSourceRef.current?.disconnect()
    meterSourceRef.current = null
    settleRef.current = null
    synthesisAbortRef.current = null
    setIsPlaying(false)
  }

  const speakText = async (text: string, signal?: AbortSignal) => {
    if (!text.trim() || signal?.aborted) return

    stopSpeaking()
    const generation = generationRef.current
    const synthesis = new AbortController()
    synthesisAbortRef.current = synthesis
    signal?.addEventListener("abort", stopSpeaking, { once: true })

    try {
      setIsPlaying(true)
      const audioUrl = await synthesizeSpeech(text, synthesis.signal)
      if (generation !== generationRef.current) {
        URL.revokeObjectURL(audioUrl)
        return
      }
      const audio = new Audio(audioUrl)
      audioRef.current = audio
      if (meterContextRef.current && meterRef.current) {
        const source = meterContextRef.current.createMediaElementSource(audio)
        source.connect(meterRef.current)
        meterSourceRef.current = source
      }
      audioURLRef.current = audioUrl
      await new Promise<void>((resolve, reject) => {
        settleRef.current = resolve
        audio.onended = () => resolve()
        audio.onerror = () => reject(new Error("Voice playback failed"))
        void audio.play().catch(reject)
      })
    } catch (error) {
      if (!synthesis.signal.aborted) throw error
    } finally {
      signal?.removeEventListener("abort", stopSpeaking)
      cleanup(generation)
    }
  }

  const stopSpeaking = () => {
    generationRef.current += 1
    synthesisAbortRef.current?.abort()
    synthesisAbortRef.current = null
    if (audioRef.current) {
      audioRef.current.pause()
      audioRef.current.currentTime = 0
    }
    settleRef.current?.()
    cleanup()
  }

  useEffect(
    () => () => {
      generationRef.current += 1
      synthesisAbortRef.current?.abort()
      audioRef.current?.pause()
      settleRef.current?.()
      if (audioURLRef.current) URL.revokeObjectURL(audioURLRef.current)
      meterSourceRef.current?.disconnect()
      if (meterContextRef.current)
        void meterContextRef.current.close().catch(() => {})
    },
    [],
  )

  return {
    isPlaying,
    speakText,
    stopSpeaking,
    prepareMeter,
    playbackLevel,
  }
}
