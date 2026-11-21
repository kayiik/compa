import {
  IconMicrophone,
  IconMicrophoneOff,
  IconPhoneCall,
  IconPhoneOff,
  IconPlayerStop,
} from "@tabler/icons-react"
import { useEffect, useEffectEvent, useId, useRef, useState } from "react"
import { useTranslation } from "react-i18next"

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { callDuration, groupCallCaptions } from "@/features/call/presentation"
import {
  type CallSnapshot,
  isCallActive,
  isTaskActive,
} from "@/features/call/store"

interface Props {
  state: CallSnapshot
  onMute: (muted: boolean) => void
  onStopTask: (id: string) => void
  onEnd: () => void
}

export function CallPanel({ state, onMute, onStopTask, onEnd }: Props) {
  const { t } = useTranslation()
  const id = useId()
  const panel = useRef<HTMLElement>(null)
  const [now, setNow] = useState(Date.now)
  const active = isCallActive(state)
  const ready = Boolean(state.callId) && active && state.phase !== "ending"
  const task = [...state.tasks].reverse().find(isTaskActive)
  const captions = groupCallCaptions(state.captions)
  const duration =
    state.ended?.duration_s ??
    (state.startedAt === null ? 0 : (now - state.startedAt) / 1000)
  useEffect(() => {
    if (!active) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [active])
  useEffect(() => {
    panel.current?.focus({ preventScroll: true })
  }, [])
  const shortcuts = useEffectEvent((event: KeyboardEvent) => {
    if (
      !active ||
      event.defaultPrevented ||
      event.repeat ||
      event.isComposing ||
      document.querySelector('[role="dialog"], [role="alertdialog"]')
    )
      return
    const target = event.target instanceof HTMLElement ? event.target : null
    if (
      target?.closest(
        'input, textarea, select, button, a, [contenteditable="true"], [role="combobox"], [role="menu"]',
      )
    )
      return
    if (event.code === "Space" && ready && !state.mutePending) {
      event.preventDefault()
      onMute(!state.muted)
    }
    if (event.key === "Escape") {
      event.preventDefault()
      onEnd()
    }
  })
  useEffect(() => {
    const listener = (event: KeyboardEvent) => shortcuts(event)
    window.addEventListener("keydown", listener)
    return () => window.removeEventListener("keydown", listener)
  }, [])

  return (
    <section
      ref={panel}
      tabIndex={-1}
      aria-labelledby={`${id}-title`}
      className="bg-card border-border mx-4 mb-8 max-h-[45vh] shrink-0 overflow-y-auto rounded-lg border px-4 py-3 outline-none md:mx-8 lg:mx-24 xl:mx-48"
    >
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
        <h2
          id={`${id}-title`}
          className="flex items-center gap-2 text-sm font-medium"
        >
          <IconPhoneCall
            className="text-muted-foreground size-4 shrink-0"
            aria-hidden="true"
          />
          {t("call.title")}
        </h2>
        <div className="text-muted-foreground flex items-center gap-3 text-xs">
          <span role="status">{t(`call.phase.${state.phase}`)}</span>
          <span
            className="tabular-nums"
            aria-label={t("call.duration", { value: callDuration(duration) })}
          >
            {callDuration(duration)}
          </span>
        </div>
      </div>

      <div
        role="log"
        aria-label={t("call.captions")}
        aria-live="polite"
        aria-relevant="additions text"
        className="mt-3 max-h-28 space-y-2 overflow-y-auto text-sm leading-6"
      >
        {captions.length === 0 ? (
          <p className="text-muted-foreground">
            {t(active ? "call.waiting" : "call.noCaptions")}
          </p>
        ) : (
          captions.slice(-2).map((caption, index) => (
            <p
              key={`${captions.length - 2 + index}-${caption.speaker}`}
              className="break-words"
            >
              <span className="text-muted-foreground mr-2 text-xs font-medium">
                {t(`call.speaker.${caption.speaker}`)}
              </span>
              {caption.text}
            </p>
          ))
        )}
      </div>
      {captions.length > 2 && (
        <details className="mt-2 text-sm">
          <summary className="text-muted-foreground w-fit cursor-pointer text-xs underline-offset-4 hover:underline focus-visible:underline">
            {t("call.fullTranscript")}
          </summary>
          <div className="mt-2 max-h-40 space-y-2 overflow-y-auto leading-6">
            {captions.map((caption, index) => (
              <p key={index} className="break-words">
                <span className="text-muted-foreground mr-2 text-xs font-medium">
                  {t(`call.speaker.${caption.speaker}`)}
                </span>
                {caption.text}
              </p>
            ))}
          </div>
        </details>
      )}
      {state.tasks.length > 0 && (
        <ul
          aria-label={t("call.tasks")}
          className="border-border mt-3 max-h-28 divide-y overflow-y-auto border-y text-xs"
        >
          {state.tasks.map((item) => (
            <li
              key={item.task_id}
              className="flex items-start justify-between gap-4 py-2"
            >
              <span className="min-w-0 break-words">{item.request}</span>
              <span className="text-muted-foreground shrink-0">
                {t(
                  item.stop_requested && isTaskActive(item)
                    ? "call.stopping"
                    : `call.task.${item.status}`,
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
      {state.tasks.some((item) => item.status === "waiting_approval") && (
        <p className="text-muted-foreground mt-2 text-xs">
          {t("call.approvalOnScreen")}
        </p>
      )}
      {state.ended && (
        <p
          role={state.ended.error_code ? "alert" : "status"}
          className="text-muted-foreground mt-2 text-xs"
        >
          {t(
            state.ended.error_code
              ? `call.error.${state.ended.error_code}`
              : "call.ended",
            { defaultValue: t("call.error.provider") },
          )}
          {!state.ended.confirmed && <span> {t("call.unconfirmed")}</span>}
        </p>
      )}
      {active && (
        <div className="bg-card sticky bottom-0 mt-3 flex flex-wrap items-center gap-2 pt-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            aria-pressed={state.muted}
            disabled={!ready || state.mutePending}
            onClick={() => onMute(!state.muted)}
          >
            {state.muted ? (
              <IconMicrophoneOff className="size-4" />
            ) : (
              <IconMicrophone className="size-4" />
            )}
            {t(state.muted ? "call.unmute" : "call.mute")}
            <kbd className="text-muted-foreground ml-1 hidden text-xs sm:inline">
              {t("call.space")}
            </kbd>
          </Button>
          <AlertDialog>
            <AlertDialogTrigger asChild>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={!ready || !task || task.stop_requested}
              >
                <IconPlayerStop className="size-4" />
                {t(task?.stop_requested ? "call.stopping" : "call.stopTask")}
              </Button>
            </AlertDialogTrigger>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>
                  {t("call.stopConfirmTitle")}
                </AlertDialogTitle>
                <AlertDialogDescription>
                  {t("call.stopConfirmDescription")}
                </AlertDialogDescription>
              </AlertDialogHeader>
              <AlertDialogFooter>
                <AlertDialogCancel>{t("common.cancel")}</AlertDialogCancel>
                <AlertDialogAction
                  onClick={() => {
                    if (task) onStopTask(task.task_id)
                  }}
                >
                  {t("call.stopTask")}
                </AlertDialogAction>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>
          <Button
            type="button"
            variant="destructive"
            size="sm"
            className="sm:ml-auto"
            onClick={onEnd}
            disabled={state.phase === "ending"}
          >
            <IconPhoneOff className="size-4" />
            {t("call.end")}
          </Button>
        </div>
      )}
    </section>
  )
}
