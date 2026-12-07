import { type KeyboardEvent, useId, useRef } from "react"
import { useTranslation } from "react-i18next"

import { Button } from "@/components/ui/button"
import type { PendingApproval } from "@/store/chat"

interface ApprovalCardProps {
  approval: PendingApproval
  onApprove: (approvalId: string) => void
  onDeny: (approvalId: string) => void
}

/**
 * The agent's approval request: the tool's name as the title, what it wants
 * to do, its redacted arguments behind a collapsed disclosure, and Deny
 * beside Approve.
 */
export function ApprovalCard({
  approval,
  onApprove,
  onDeny,
}: ApprovalCardProps) {
  const { t } = useTranslation()
  const baseId = useId()
  const titleId = `${baseId}-title`
  const summaryId = `${baseId}-summary`
  const cardRef = useRef<HTMLElement>(null)
  // Sent and not refused: wait for approval.resolved. Expiry is the server's
  // to decide (approval.resolved removes the card), not the client clock's.
  const disabled = Boolean(approval.requestId) && !approval.error
  const hasArgs = approval.args.trim() !== ""

  const answer = (approve: boolean) => {
    if (disabled) return
    // Before the controls disable, so focus doesn't fall to body.
    cardRef.current?.focus({ preventScroll: true })
    if (approve) onApprove(approval.approvalId)
    else onDeny(approval.approvalId)
  }

  // Escape does nothing here: denying a tool call must be a deliberate
  // click, not an accidental keypress.
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (disabled || event.nativeEvent.isComposing) return
    if (event.key === "Escape") {
      event.preventDefault()
    }
  }

  return (
    <section
      ref={cardRef}
      tabIndex={-1}
      aria-labelledby={titleId}
      aria-describedby={summaryId}
      onKeyDown={onKeyDown}
      className="bg-card border-border/60 flex w-full max-w-xl flex-col gap-3 rounded-lg border px-4 py-3 outline-none"
    >
      <h2 id={titleId} className="text-foreground text-sm font-medium">
        {t("chat.approval.title", { tool: approval.tool })}
      </h2>

      <p id={summaryId} className="text-foreground text-sm leading-6">
        {approval.summary}
      </p>

      {hasArgs && (
        <details className="text-sm">
          <summary className="text-muted-foreground hover:text-foreground w-fit cursor-pointer text-xs outline-none focus-visible:underline">
            {t("chat.approval.details")}
          </summary>
          <pre className="bg-muted/60 mt-2 max-h-48 overflow-auto rounded-md p-2 font-mono text-xs leading-5 break-words whitespace-pre-wrap">
            {approval.args}
          </pre>
        </details>
      )}

      {approval.error && (
        <p role="alert" className="text-destructive text-sm">
          {approval.error}
        </p>
      )}

      <p aria-live="polite" role="status" className="sr-only">
        {disabled ? t("chat.approval.sending") : ""}
      </p>

      <div className="flex items-center justify-end gap-2">
        <Button
          type="button"
          variant="secondary"
          size="sm"
          disabled={disabled}
          aria-label={t("chat.approval.deny")}
          onClick={() => answer(false)}
        >
          {t("chat.approval.deny")}
        </Button>
        <Button
          type="button"
          size="sm"
          disabled={disabled}
          aria-label={t("chat.approval.approve")}
          onClick={() => answer(true)}
        >
          {t("chat.approval.approve")}
        </Button>
      </div>
    </section>
  )
}
