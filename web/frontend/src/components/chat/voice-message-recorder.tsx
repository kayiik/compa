import {
  IconLoader2,
  IconMicrophone,
  IconPlayerStop,
} from "@tabler/icons-react"
import { useEffect, useId, useRef, useState } from "react"
import { createPortal } from "react-dom"
import { useTranslation } from "react-i18next"

import { Button } from "@/components/ui/button"
import {
  type WavRecorderController,
  startWavRecording,
} from "@/features/voice/audio-io/recording"

const MAX_BYTES = 8 << 20
// 16 kHz mono PCM reaches the byte cap before the five-minute duration cap.
const MAX_SECONDS = Math.min(300, Math.floor((MAX_BYTES - 44) / 32_000))

async function dataURL(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result))
    reader.onerror = () => reject(new Error("Could not read recording"))
    reader.readAsDataURL(blob)
  })
}

export function VoiceMessageRecorder({
  disabled,
  onStart,
  onRecordingChange,
  onSend,
  panel,
}: {
  disabled: boolean
  onStart: () => void
  onRecordingChange: (active: boolean) => void
  onSend: (voice: { dataUrl: string; durationMs: number }) => Promise<boolean>
  panel: HTMLDivElement | null
}) {
  const { t } = useTranslation()
  const id = useId()
  const [phase, setPhase] = useState<
    "idle" | "starting" | "recording" | "review" | "sending"
  >("idle")
  const [seconds, setSeconds] = useState(0)
  const [draft, setDraft] = useState<{ blob: Blob; url: string } | null>(null)
  const [error, setError] = useState(false)
  const recorder = useRef<WavRecorderController | null>(null)
  const timer = useRef<ReturnType<typeof setInterval> | null>(null)
  const preview = useRef("")
  const generation = useRef(0)

  const clearTimer = () => {
    if (timer.current !== null) clearInterval(timer.current)
    timer.current = null
  }
  const cancel = () => {
    generation.current++
    clearTimer()
    recorder.current?.cancel()
    recorder.current = null
    if (preview.current) URL.revokeObjectURL(preview.current)
    preview.current = ""
    setDraft(null)
    setPhase("idle")
    setError(false)
    onRecordingChange(false)
  }
  const finish = async () => {
    const controller = recorder.current
    if (!controller) return
    const token = generation.current
    recorder.current = null
    clearTimer()
    onRecordingChange(false)
    try {
      const blob = await controller.stop()
      if (generation.current !== token) return
      if (blob.size <= 44 || blob.size > MAX_BYTES)
        throw new Error("Invalid recording size")
      const url = URL.createObjectURL(blob)
      preview.current = url
      setDraft({ blob, url })
      setPhase("review")
    } catch {
      if (generation.current !== token) return
      setError(true)
      setPhase("idle")
    }
  }
  const start = async () => {
    if (disabled || phase !== "idle") return
    const token = ++generation.current
    onStart()
    onRecordingChange(true)
    setPhase("starting")
    setSeconds(0)
    setError(false)
    try {
      const controller = await startWavRecording({
        maxDurationSeconds: MAX_SECONDS,
      })
      if (generation.current !== token) {
        controller.cancel()
        return
      }
      recorder.current = controller
      setPhase("recording")
      const began = Date.now()
      timer.current = setInterval(() => {
        const elapsed = Math.floor((Date.now() - began) / 1000)
        setSeconds(Math.min(elapsed, MAX_SECONDS))
        if (elapsed >= MAX_SECONDS) void finish()
      }, 500)
    } catch {
      if (generation.current !== token) return
      setError(true)
      setPhase("idle")
      onRecordingChange(false)
    }
  }
  const send = async () => {
    if (!draft || disabled || phase !== "review") return
    const token = generation.current
    setPhase("sending")
    setError(false)
    try {
      const encoded = await dataURL(draft.blob)
      if (generation.current !== token) return
      const sent = await onSend({
        dataUrl: encoded,
        durationMs: Math.round(((draft.blob.size - 44) / 32_000) * 1000),
      })
      if (generation.current !== token) return
      if (sent) cancel()
      else {
        setError(true)
        setPhase("review")
      }
    } catch {
      if (generation.current !== token) return
      setError(true)
      setPhase("review")
    }
  }

  useEffect(
    () => () => {
      generation.current++
      if (timer.current !== null) clearInterval(timer.current)
      recorder.current?.cancel()
      if (preview.current) URL.revokeObjectURL(preview.current)
      onRecordingChange(false)
    },
    [onRecordingChange],
  )

  return (
    <>
      <Button
        type="button"
        variant="ghost"
        size="icon"
        disabled={disabled || phase !== "idle"}
        onClick={() => void start()}
        aria-label={t("chat.voice.recordMessage")}
        title={t("chat.voice.recordMessage")}
        aria-controls={phase === "idle" ? undefined : id}
        className="text-muted-foreground size-8 rounded-full"
      >
        <IconMicrophone className="size-4" />
      </Button>
      {panel &&
        (phase !== "idle" || error) &&
        createPortal(
          <div
            id={id}
            className="mb-3 flex flex-wrap items-center gap-3 border-b pb-3"
          >
            {draft ? (
              <audio
                controls
                preload="metadata"
                src={draft.url}
                aria-label={t("chat.voice.messageAudio")}
                className="h-10 w-full min-w-0 flex-1 basis-44"
              />
            ) : (
              <span className="flex-1 text-sm tabular-nums" role="status">
                {phase === "recording"
                  ? t("chat.voice.recording", { seconds })
                  : phase === "starting"
                    ? t("chat.voice.microphoneStarting")
                    : t("chat.voice.microphoneFailed")}
              </span>
            )}
            {error && draft && (
              <p role="alert" className="w-full text-sm">
                {t("chat.voice.messageSendFailed")}
              </p>
            )}
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={cancel}
              disabled={phase === "sending"}
            >
              {t("common.cancel")}
            </Button>
            {phase === "recording" && (
              <Button type="button" size="sm" onClick={() => void finish()}>
                <IconPlayerStop className="size-4" />
                {t("chat.voice.reviewRecording")}
              </Button>
            )}
            {draft && (
              <Button
                type="button"
                size="sm"
                onClick={() => void send()}
                disabled={disabled || phase === "sending"}
              >
                {phase === "sending" && (
                  <IconLoader2 className="size-4 animate-spin" />
                )}
                {t("chat.voice.sendRecording")}
              </Button>
            )}
          </div>,
          panel,
        )}
    </>
  )
}
