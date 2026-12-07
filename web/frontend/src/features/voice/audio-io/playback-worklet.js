import { PlaybackQueue } from "./pcm"

class CompaPlayback extends globalThis.AudioWorkletProcessor {
  constructor(options) {
    super()
    this.queue = new PlaybackQueue(
      options.processorOptions.rate,
      options.processorOptions.maxSamples,
    )
    this.elapsed = 0
    this.port.onmessage = ({ data }) => {
      if (data.type === "flush") {
        this.queue.flush()
        this.port.postMessage({ level: 0 })
      } else if (
        data.pcm instanceof ArrayBuffer &&
        !this.queue.push(new Int16Array(data.pcm))
      ) {
        this.queue.flush()
        this.port.postMessage({ error: "playback_overflow" })
      }
    }
  }

  process(_inputs, outputs) {
    const output = outputs[0]?.[0]
    if (output) {
      const level = this.queue.render(output, globalThis.sampleRate)
      this.elapsed += output.length
      if (this.elapsed >= globalThis.sampleRate / 25) {
        this.elapsed = 0
        this.port.postMessage({ level })
      }
    }
    return true
  }
}

globalThis.registerProcessor("compa-playback", CompaPlayback)
