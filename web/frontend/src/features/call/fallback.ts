import type { CallSnapshot } from "./store"

export function shouldOfferHandsFree(
  sessionId: string,
  currentSessionId: string,
  state: CallSnapshot,
  available: boolean,
  gatewayRunning: boolean,
) {
  const end = state.ended
  return (
    sessionId === currentSessionId &&
    available &&
    gatewayRunning &&
    end?.fallback === "hands_free" &&
    ["auth", "quota", "network", "provider", "not_configured"].includes(
      end.error_code ?? end.reason,
    )
  )
}

export function shouldStartHandsFree(
  sessionId: string,
  currentSessionId: string,
  state: CallSnapshot,
  available: boolean,
  gatewayRunning: boolean,
) {
  return (
    !state.muted &&
    shouldOfferHandsFree(
      sessionId,
      currentSessionId,
      state,
      available,
      gatewayRunning,
    )
  )
}
