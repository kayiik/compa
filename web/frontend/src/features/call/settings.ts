import {
  type CallConfig,
  DEFAULT_CALL_CONFIG,
} from "@/features/voice/voice-client"

export function validCallConfig(value?: CallConfig) {
  if (!value) return true
  value = { ...DEFAULT_CALL_CONFIG, ...value }
  return (
    (!value.target || /^[a-z0-9][a-z0-9._-]*\/\S+$/.test(value.target)) &&
    (!value.language ||
      /^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$/.test(value.language)) &&
    value.language.length <= 32 &&
    Number.isInteger(value.max_minutes) &&
    value.max_minutes > 0 &&
    Number.isInteger(value.idle_seconds) &&
    value.idle_seconds > 0
  )
}
