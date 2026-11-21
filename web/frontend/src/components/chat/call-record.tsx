import { IconPhoneCall } from "@tabler/icons-react"
import { useTranslation } from "react-i18next"

import { callDuration, groupCallCaptions } from "@/features/call/presentation"
import type { CallRecord } from "@/features/call/protocol"

export function CallRecordItem({ record }: { record: CallRecord }) {
  const { t } = useTranslation()
  const captions = groupCallCaptions(record.captions ?? [])
  return (
    <details className="border-border text-muted-foreground w-full rounded-lg border text-sm">
      <summary className="hover:bg-muted/40 focus-visible:ring-ring flex cursor-pointer items-center gap-2 rounded-lg px-4 py-3 outline-none focus-visible:ring-2">
        <IconPhoneCall className="size-4 shrink-0" aria-hidden="true" />
        <span>
          {t("call.record.title", {
            duration: callDuration(record.duration_s),
          })}
        </span>
      </summary>
      <div
        aria-label={t("call.record.transcript")}
        className="border-border max-h-80 space-y-3 overflow-y-auto border-t px-4 py-3 leading-6"
      >
        {captions.length === 0 ? (
          <p>{t("call.record.noTranscript")}</p>
        ) : (
          captions.map((caption, index) => (
            <p key={index} className="text-foreground break-words">
              <span className="text-muted-foreground mr-2 text-xs font-medium">
                {t(`call.speaker.${caption.speaker}`)}
              </span>
              {caption.text}
            </p>
          ))
        )}
        {!record.confirmed && (
          <p className="text-muted-foreground text-xs">
            {t("call.unconfirmed")}
          </p>
        )}
      </div>
    </details>
  )
}
