import { useEffect, useRef, useState } from "react"

import { CallClient } from "./client"
import type { CallTask } from "./protocol"
import { type CallSnapshot, initialCall, isCallActive } from "./store"

interface Options {
  sessionId: string
  selection: string
  module: string
  language?: string
  fallback: "none" | "hands_free"
  onEnded: (sessionId: string, state: CallSnapshot) => void
  onTask?: (sessionId: string, callId: string, task: CallTask) => void
}

export function useCall(options: Options) {
  const latest = useRef(options)
  const [state, setState] = useState(() => initialCall(options.sessionId))
  const client = useRef<CallClient | null>(null)
  useEffect(() => {
    latest.current = options
  }, [options])
  useEffect(() => {
    const current = new CallClient({
      onChange: setState,
      onEnded: (sessionId, state) => latest.current.onEnded(sessionId, state),
      onTask: (sessionId, callId, task) =>
        latest.current.onTask?.(sessionId, callId, task),
    })
    client.current = current
    return () => {
      current.dispose()
      client.current = null
    }
  }, [])
  useEffect(() => {
    client.current?.setSession(options.sessionId)
  }, [options.sessionId])
  return {
    state,
    active: isCallActive(state),
    start: () => client.current?.start({ ...latest.current }),
    end: () => client.current?.end(),
    dismiss: () => client.current?.dismiss(),
    mute: (value: boolean) => client.current?.mute(value),
    stopTask: (id: string) => client.current?.stopTask(id),
  }
}
