import { type ComputeState, getComputeState } from "@/api/compute"

let cached: ComputeState | null = null
const listeners = new Set<(state: ComputeState | null) => void>()

export function publishComputeState(state: ComputeState) {
  cached = state
  for (const listener of listeners) listener(cached)
}

export function subscribeComputeState(
  listener: (state: ComputeState | null) => void,
) {
  listeners.add(listener)
  if (cached) listener(cached)
  return () => {
    listeners.delete(listener)
  }
}

export async function refreshComputeState() {
  const state = await getComputeState()
  publishComputeState(state)
  return state
}
