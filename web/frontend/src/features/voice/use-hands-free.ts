import { useEffect, useRef, useState } from "react"

import type { ChatMessage } from "@/store/chat"

import { HandsFreeController, type HandsFreeStatus } from "./hands-free"
import { transcribeAudioBlob } from "./voice-client"

interface Options {
  sessionId: string
  messages: ChatMessage[]
  turnActive: boolean
  send: (
    text: string,
    sessionId: string,
    signal: AbortSignal,
  ) => Promise<boolean>
  stopTask: (sessionId: string) => boolean
  speak: (text: string, signal?: AbortSignal) => Promise<void>
  playbackLevel: () => number
  onError: (error: unknown) => void
}

export function useHandsFree(options: Options) {
  const latest = useRef(options)
  const controller = useRef<HandsFreeController | null>(null)
  const [status, setStatus] = useState<HandsFreeStatus>("idle")
  useEffect(() => {
    latest.current = options
  }, [options])
  useEffect(() => {
    const current = new HandsFreeController({
      send: (text, id, signal) => latest.current.send(text, id, signal),
      stopTask: (id) => latest.current.stopTask(id),
      transcribe: transcribeAudioBlob,
      speak: (text, signal) => latest.current.speak(text, signal),
      playbackLevel: () => latest.current.playbackLevel(),
      onStatus: setStatus,
      onError: (error) => latest.current.onError(error),
    })
    controller.current = current
    return () => {
      current.end()
      controller.current = null
    }
  }, [options.sessionId])
  useEffect(() => {
    const parts: string[] = []
    let requestId = ""
    for (let i = options.messages.length - 1; i >= 0; i--) {
      const message = options.messages[i]
      if (message.role === "user") {
        requestId = message.id
        break
      }
      if ((message.kind ?? "normal") === "normal" && !message.placeholder)
        parts.unshift(message.content)
    }
    controller.current?.updateReply({
      sessionId: options.sessionId,
      requestId,
      text: parts.join("\n\n"),
      turnActive: options.turnActive,
    })
  }, [options.messages, options.sessionId, options.turnActive])

  return {
    active: status !== "idle",
    status,
    start: (stopOnEnd = true) =>
      controller.current?.start(
        options.sessionId,
        options.turnActive,
        stopOnEnd,
      ),
    end: (stopTask?: boolean) => controller.current?.end(stopTask),
    stopSpeaking: () => controller.current?.stopSpeaking(),
  }
}
