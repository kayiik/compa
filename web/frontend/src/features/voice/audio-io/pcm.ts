export type PCMRate = 16000 | 24000

export interface PCMFrame {
  pcm: Int16Array
  level: number
}

/** Streaming mono resampling into 20 ms PCM16 frames. Position and filter
 * history survive input-block boundaries (which need not align with frames). */
export class CaptureFrames {
  private position = 0
  private nextOutput = 0
  private previous = 0
  private filtered = 0
  private frame: Int16Array
  private offset = 0
  private squareSum = 0
  private readonly alpha: number
  private readonly step: number

  constructor(inputRate: number, rate: PCMRate) {
    if (!Number.isFinite(inputRate) || inputRate <= 0)
      throw new Error("Invalid input sample rate")
    this.step = inputRate / rate
    this.alpha =
      inputRate > rate
        ? 1 - Math.exp((-2 * Math.PI * rate * 0.45) / inputRate)
        : 1
    this.frame = new Int16Array(rate / 50)
  }

  push(input: Float32Array): PCMFrame[] {
    const frames: PCMFrame[] = []
    for (const sample of input) {
      const value = Number.isFinite(sample)
        ? Math.max(-1, Math.min(1, sample))
        : 0
      this.filtered += this.alpha * (value - this.filtered)
      while (this.nextOutput <= this.position) {
        const mix = Math.max(0, this.nextOutput - (this.position - 1))
        const output = this.previous + (this.filtered - this.previous) * mix
        this.frame[this.offset++] = output < 0 ? output * 32768 : output * 32767
        this.squareSum += output * output
        this.nextOutput += this.step
        if (this.offset === this.frame.length) {
          frames.push({
            pcm: this.frame,
            level: Math.sqrt(this.squareSum / this.frame.length),
          })
          this.frame = new Int16Array(this.frame.length)
          this.offset = 0
          this.squareSum = 0
        }
      }
      this.previous = this.filtered
      this.position++
    }
    return frames
  }
}

/** A bounded PCM queue resampled to the actual output-device rate. */
export class PlaybackQueue {
  private chunks: Int16Array[] = []
  private head = 0
  private offset = 0
  private fraction = 0
  private available = 0
  private readonly rate: PCMRate
  private readonly maxSamples: number

  constructor(rate: PCMRate, maxSamples = rate * 30) {
    this.rate = rate
    this.maxSamples = maxSamples
  }

  push(pcm: Int16Array): boolean {
    if (this.available + pcm.length > this.maxSamples) return false
    if (pcm.length) this.chunks.push(pcm)
    this.available += pcm.length
    return true
  }

  flush() {
    this.chunks = []
    this.head = this.offset = this.available = this.fraction = 0
  }

  render(output: Float32Array, outputRate: number): number {
    let squareSum = 0
    const step = this.rate / outputRate
    for (let i = 0; i < output.length; i++) {
      if (this.available === 0) {
        output[i] = 0
        this.fraction = 0
        continue
      }
      const first = this.chunks[this.head]
      const a = first[this.offset]
      const b =
        this.offset + 1 < first.length
          ? first[this.offset + 1]
          : (this.chunks[this.head + 1]?.[0] ?? a)
      output[i] = (a + (b - a) * this.fraction) / 32768
      squareSum += output[i] * output[i]
      this.fraction += step
      let consume = Math.floor(this.fraction)
      this.fraction -= consume
      while (consume > 0 && this.available > 0) {
        const remaining = this.chunks[this.head].length - this.offset
        const take = Math.min(consume, remaining)
        this.offset += take
        this.available -= take
        consume -= take
        if (this.offset === this.chunks[this.head].length) {
          this.head++
          this.offset = 0
        }
      }
    }
    if (this.head > 128 || this.available === 0) {
      this.chunks = this.chunks.slice(this.head)
      this.head = 0
    }
    return Math.sqrt(squareSum / output.length) || 0
  }
}
