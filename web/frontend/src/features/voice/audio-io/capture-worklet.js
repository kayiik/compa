import { CaptureFrames } from "./pcm"

class CompaCapture extends globalThis.AudioWorkletProcessor {
  constructor(options) {
    super()
    this.frames = new CaptureFrames(
      globalThis.sampleRate,
      options.processorOptions.rate,
    )
  }

  process(inputs) {
    const mono = inputs[0]?.[0]
    if (mono) {
      for (const { pcm, level } of this.frames.push(mono)) {
        this.port.postMessage({ pcm: pcm.buffer, level }, [pcm.buffer])
      }
    }
    return true
  }
}

globalThis.registerProcessor("compa-capture", CompaCapture)
