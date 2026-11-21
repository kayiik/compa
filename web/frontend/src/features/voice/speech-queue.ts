/** Sequential sentence playback. Flushing aborts synthesis/playback and fences
 * late completions, so an old sentence cannot restart a new conversation. */
export class SpeechQueue {
  private pending: string[] = []
  private abort: AbortController | null = null
  private running = false
  private generation = 0
  private readonly speak: (text: string, signal: AbortSignal) => Promise<void>
  private readonly onIdle: () => void
  private readonly onError: (error: unknown) => void

  constructor({
    speak,
    onIdle = () => {},
    onError = () => {},
  }: {
    speak: (text: string, signal: AbortSignal) => Promise<void>
    onIdle?: () => void
    onError?: (error: unknown) => void
  }) {
    this.speak = speak
    this.onIdle = onIdle
    this.onError = onError
  }

  get active() {
    return this.running || this.pending.length > 0
  }

  enqueue(sentence: string) {
    if (!sentence.trim()) return
    this.pending.push(sentence)
    void this.pump()
  }

  flush() {
    this.generation++
    this.pending = []
    this.abort?.abort()
    this.abort = null
    this.running = false
  }

  private async pump() {
    if (this.running) return
    const generation = this.generation
    this.running = true
    try {
      while (generation === this.generation && this.pending.length) {
        const abort = new AbortController()
        this.abort = abort
        try {
          await this.speak(this.pending.shift()!, abort.signal)
        } catch (error) {
          if (!abort.signal.aborted && generation === this.generation) {
            this.flush()
            this.onError(error)
          }
          return
        }
      }
    } finally {
      if (generation === this.generation) {
        this.abort = null
        this.running = false
        this.onIdle()
      }
    }
  }
}
