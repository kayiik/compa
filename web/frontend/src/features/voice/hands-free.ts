import { openCapture } from "./audio-io/audio-io"
import { encodePCM16Wav } from "./audio-io/wav"
import { SentenceStream } from "./sentence-stream"
import { SpeechQueue } from "./speech-queue"
import { NoSpeechError } from "./voice-client"

export type HandsFreeStatus =
  "idle" | "listening" | "transcribing" | "waiting" | "speaking"

export class HandsFreeStopError extends Error {
  constructor() {
    super("The agent stop request could not be sent")
    this.name = "HandsFreeStopError"
  }
}

interface HandsFreeOptions {
  send: (
    text: string,
    sessionId: string,
    signal: AbortSignal,
  ) => Promise<boolean>
  stopTask: (sessionId: string) => boolean
  transcribe: (blob: Blob, signal: AbortSignal) => Promise<string>
  speak: (text: string, signal: AbortSignal) => Promise<void>
  playbackLevel: () => number
  capture?: typeof openCapture
  onStatus?: (status: HandsFreeStatus) => void
  onError?: (error: unknown) => void
}

export interface HandsFreeReply {
  sessionId: string
  requestId: string
  text: string
  turnActive: boolean
}

/** One persistent microphone, ordered STT/send, streamed sentence playback,
 * and an explicit End that cancels both audio and the session's agent task. */
export class HandsFreeController {
  private readonly options: HandsFreeOptions
  private readonly speech: SpeechQueue
  private readonly sentences = new SentenceStream()
  private capture: Awaited<ReturnType<typeof openCapture>> | null = null
  private transcribing: AbortController | null = null
  private generation = 0
  private enabled = false
  private sessionId = ""
  private turnActive = false
  private stopOnEnd = true
  private allowReplies = false
  private requestId = ""
  private blockedRequest: string | null = null
  private currentStatus: HandsFreeStatus = "idle"
  private preRoll: Int16Array[] = []
  private preRollSamples = 0
  private utterance: Int16Array[] = []
  private utteranceSamples = 0
  private pending: Blob[] = []
  private pumping = false
  private voicedMs = 0
  private silenceMs = 0
  private idleMs = 0
  private noiseFloor = 0.005

  constructor(options: HandsFreeOptions) {
    this.options = options
    this.speech = new SpeechQueue({
      speak: options.speak,
      onIdle: () => this.refresh(),
      onError: (error) => this.fail(error),
    })
  }

  get active() {
    return this.enabled
  }
  get status() {
    return this.currentStatus
  }

  async start(
    sessionId: string,
    turnActive = false,
    stopOnEnd = true,
  ): Promise<boolean> {
    if (this.enabled) return true
    const generation = ++this.generation
    this.enabled = true
    this.sessionId = sessionId
    this.turnActive = turnActive
    this.stopOnEnd = stopOnEnd
    this.allowReplies = false
    this.requestId = ""
    this.blockedRequest = null
    this.noiseFloor = 0.005
    this.sentences.reset()
    this.resetUtterance()
    this.setStatus("listening")
    try {
      const capture = await (this.options.capture ?? openCapture)({
        rate: 16000,
        onFrame: (pcm) => {
          if (generation === this.generation) this.frame(pcm)
        },
      })
      if (!this.enabled || generation !== this.generation) {
        capture.dispose()
        return false
      }
      this.capture = capture
      return true
    } catch (error) {
      if (generation === this.generation) this.fail(error)
      return false
    }
  }

  end(stopTask = this.stopOnEnd) {
    if (!this.enabled) return
    const shouldStop = stopTask && this.turnActive
    this.enabled = false
    this.generation++
    this.capture?.dispose()
    this.capture = null
    this.transcribing?.abort()
    this.transcribing = null
    this.pending = []
    this.pumping = false
    this.speech.flush()
    this.resetUtterance()
    this.setStatus("idle")
    if (shouldStop && !this.options.stopTask(this.sessionId))
      this.options.onError?.(new HandsFreeStopError())
    this.turnActive = false
  }

  /** Stop only speech (or barge in); agent work continues until explicit End. */
  stopSpeaking() {
    this.speech.flush()
    this.blockedRequest = this.requestId
    this.refresh()
  }

  updateReply(reply: HandsFreeReply) {
    if (!this.enabled || reply.sessionId !== this.sessionId) return
    this.turnActive = reply.turnActive
    if (reply.requestId !== this.requestId) {
      this.requestId = reply.requestId
      this.sentences.reset()
      this.speech.flush()
      if (this.blockedRequest !== this.requestId) this.blockedRequest = null
    }
    if (
      this.allowReplies &&
      this.blockedRequest !== this.requestId &&
      this.utterance.length === 0
    ) {
      const result = this.sentences.update(reply.text, !reply.turnActive)
      if (result.revised) this.speech.flush()
      for (const sentence of result.sentences) this.speech.enqueue(sentence)
    }
    this.refresh()
  }

  private setStatus(status: HandsFreeStatus) {
    if (status === this.currentStatus) return
    this.currentStatus = status
    this.options.onStatus?.(status)
  }

  private refresh() {
    if (!this.enabled) return
    this.setStatus(
      this.utterance.length
        ? "listening"
        : this.pumping
          ? "transcribing"
          : this.speech.active
            ? "speaking"
            : this.turnActive
              ? "waiting"
              : "listening",
    )
  }

  private resetUtterance() {
    this.preRoll = []
    this.preRollSamples = 0
    this.utterance = []
    this.utteranceSamples = 0
    this.voicedMs = this.silenceMs = this.idleMs = 0
  }

  private frame(pcm: Int16Array) {
    if (!this.enabled || pcm.length === 0) return
    const ms = (pcm.length / 16000) * 1000
    let squareSum = 0
    for (const sample of pcm) squareSum += (sample / 32768) ** 2
    const level = Math.sqrt(squareSum / pcm.length)
    // Provisional echo margin: physical speaker/headphone measurements are
    // still required by spec 004 T6. Do not claim echo immunity from unit tests.
    const playback = Math.max(0, this.options.playbackLevel())
    const threshold = Math.max(
      0.012,
      this.noiseFloor * 2.5,
      playback * 0.2 + 0.008,
    )
    const voiced = level >= threshold
    this.idleMs += ms
    if (this.utterance.length === 0) {
      this.preRoll.push(pcm)
      this.preRollSamples += pcm.length
      while (this.preRollSamples > 6400 && this.preRoll.length > 1)
        this.preRollSamples -= this.preRoll.shift()!.length
      if (voiced) this.voicedMs += ms
      else {
        this.voicedMs = 0
        if (!this.speech.active)
          this.noiseFloor = this.noiseFloor * 0.98 + level * 0.02
      }
      if (this.voicedMs >= 250) {
        this.utterance = this.preRoll
        this.utteranceSamples = this.preRollSamples
        this.preRoll = []
        this.preRollSamples = 0
        this.stopSpeaking()
      } else if (this.idleMs >= 12_000) {
        this.resetUtterance() // silence keeps listening; it does not end the session
      }
    } else {
      this.utterance.push(pcm)
      this.utteranceSamples += pcm.length
      this.silenceMs = voiced ? 0 : this.silenceMs + ms
      if (this.silenceMs >= 800 || this.utteranceSamples >= 16000 * 60) {
        if (this.pending.length >= 4) {
          this.fail(
            new Error("Speech-to-text could not keep up with the microphone"),
          )
          return
        }
        this.pending.push(encodePCM16Wav(this.utterance, 16000))
        this.resetUtterance()
        void this.pump()
      }
    }
    this.refresh()
  }

  private async pump() {
    if (this.pumping) return
    const generation = this.generation
    this.pumping = true
    try {
      while (
        this.enabled &&
        generation === this.generation &&
        this.pending.length
      ) {
        const abort = new AbortController()
        this.transcribing = abort
        let text = ""
        try {
          text = (
            await this.options.transcribe(this.pending.shift()!, abort.signal)
          ).trim()
        } catch (error) {
          if (!(error instanceof NoSpeechError) && !abort.signal.aborted)
            throw error
        }
        if (!this.enabled || generation !== this.generation) return
        if (!text) continue
        this.allowReplies = true
        this.blockedRequest = this.requestId
        this.turnActive = true
        if (!(await this.options.send(text, this.sessionId, abort.signal)))
          throw new Error("The voice transcript could not be sent")
        if (!this.enabled || generation !== this.generation) return
      }
    } catch (error) {
      if (generation === this.generation) this.fail(error)
    } finally {
      if (generation === this.generation) {
        this.transcribing = null
        this.pumping = false
        this.refresh()
      }
    }
  }

  private fail(error: unknown) {
    this.end(false)
    this.options.onError?.(error)
  }
}
