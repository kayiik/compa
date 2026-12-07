import { useTranslation } from "react-i18next"

import { Button } from "@/components/ui/button"
import type { CallSnapshot } from "@/features/call/store"

export function CallNotice({
  state,
  onDismiss,
  onFallback,
}: {
  state: CallSnapshot
  onDismiss: () => void
  onFallback?: () => void
}) {
  const { t } = useTranslation()
  if (!state.ended?.error_code) return null
  return (
    <div className="border-border bg-card mx-4 mb-8 flex shrink-0 flex-col items-stretch gap-3 rounded-lg border px-4 py-3 text-sm sm:flex-row sm:items-center md:mx-8 lg:mx-24 xl:mx-48">
      <div role="alert" className="min-w-0 flex-1">
        <p>
          {t(`call.error.${state.ended.error_code}`, {
            defaultValue: t("call.error.provider"),
          })}
        </p>
        {state.muted && onFallback && (
          <p className="text-muted-foreground mt-1 text-xs">
            {t("call.mutedFallback")}
          </p>
        )}
      </div>
      <div className="flex shrink-0 flex-wrap items-center gap-2">
        {onFallback && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={onFallback}
          >
            {t(
              state.muted ? "call.resumeHandsFree" : "call.settings.handsFree",
            )}
          </Button>
        )}
        <Button type="button" variant="ghost" size="sm" onClick={onDismiss}>
          {t("common.dismiss")}
        </Button>
      </div>
    </div>
  )
}
