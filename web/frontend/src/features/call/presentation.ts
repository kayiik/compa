import type { CallCaption } from "./protocol"

export function callDuration(seconds: number) {
  const value = Math.max(0, Math.floor(seconds))
  return `${Math.floor(value / 60)}:${String(value % 60).padStart(2, "0")}`
}

export function groupCallCaptions(captions: readonly CallCaption[]) {
  const groups: Array<{ speaker: CallCaption["speaker"]; text: string }> = []
  for (const caption of captions) {
    const previous = groups.at(-1)
    if (previous?.speaker === caption.speaker) previous.text += caption.text
    else groups.push({ speaker: caption.speaker, text: caption.text })
  }
  return groups
}
