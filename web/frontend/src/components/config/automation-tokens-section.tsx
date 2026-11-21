import {
  IconCheck,
  IconCopy,
  IconKey,
  IconPlus,
  IconTrash,
} from "@tabler/icons-react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { type FormEvent, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"

import {
  type AutomationToken,
  createAutomationToken,
  getAutomationTokens,
  revokeAutomationToken,
} from "@/api/automation"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { useCopyToClipboard } from "@/hooks/use-copy-to-clipboard"

const TOKEN_QUERY_KEY = ["automation", "tokens"] as const

function formatTokenTime(value: string | undefined, fallback: string): string {
  if (!value) return fallback
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return fallback
  return new Intl.DateTimeFormat(undefined, {
    dateStyle: "medium",
    timeStyle: "short",
  }).format(date)
}

function TokenMetadata({ token }: { token: AutomationToken }) {
  const { t } = useTranslation()
  return (
    <p className="text-muted-foreground text-xs tabular-nums">
      {t("pages.config.automation_created", {
        value: formatTokenTime(token.created_at, t("common.unknown")),
      })}
      {" · "}
      {t("pages.config.automation_last_used", {
        value: formatTokenTime(
          token.last_used_at,
          t("pages.config.automation_never"),
        ),
      })}
    </p>
  )
}

export function AutomationTokensSection() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const { copy, isCopied } = useCopyToClipboard()
  const [name, setName] = useState("")
  const [createdToken, setCreatedToken] = useState<string | null>(null)
  const [pendingRevoke, setPendingRevoke] = useState<AutomationToken | null>(
    null,
  )

  const tokensQuery = useQuery({
    queryKey: TOKEN_QUERY_KEY,
    queryFn: getAutomationTokens,
  })
  const createMutation = useMutation({
    mutationFn: createAutomationToken,
    onSuccess: ({ token }) => {
      setName("")
      setCreatedToken(token)
      void queryClient.invalidateQueries({ queryKey: TOKEN_QUERY_KEY })
    },
    onError: (error) => {
      toast.error(
        error instanceof Error
          ? error.message
          : t("pages.config.automation_create_error"),
      )
    },
  })
  const revokeMutation = useMutation({
    mutationFn: revokeAutomationToken,
    onSuccess: () => {
      setPendingRevoke(null)
      void queryClient.invalidateQueries({ queryKey: TOKEN_QUERY_KEY })
    },
    onError: (error) => {
      toast.error(
        error instanceof Error
          ? error.message
          : t("pages.config.automation_revoke_error"),
      )
    },
  })

  const handleCreate = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const trimmedName = name.trim()
    if (!trimmedName || createMutation.isPending) return
    createMutation.mutate(trimmedName)
  }
  const handleCopy = async () => {
    if (!createdToken) return
    if (!(await copy(createdToken)))
      toast.error(t("pages.config.automation_copy_error"))
  }
  const tokens = Array.isArray(tokensQuery.data?.tokens)
    ? tokensQuery.data.tokens
    : []

  return (
    <>
      <Card size="sm">
        <CardHeader className="border-border border-b">
          <CardTitle className="flex items-center gap-2">
            <IconKey className="size-4" aria-hidden="true" />
            {t("pages.config.automation_title")}
          </CardTitle>
          <CardDescription>
            {t("pages.config.automation_description")}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-5 pt-5">
          <form
            onSubmit={handleCreate}
            className="flex flex-col gap-2 sm:flex-row"
          >
            <label className="sr-only" htmlFor="automation-token-name">
              {t("pages.config.automation_name")}
            </label>
            <Input
              id="automation-token-name"
              value={name}
              maxLength={80}
              onChange={(event) => setName(event.target.value)}
              placeholder={t("pages.config.automation_name_placeholder")}
              disabled={createMutation.isPending}
              className="sm:max-w-sm"
            />
            <Button
              type="submit"
              disabled={!name.trim() || createMutation.isPending}
              className="shrink-0"
            >
              <IconPlus className="size-4" />
              {createMutation.isPending
                ? t("pages.config.automation_creating")
                : t("pages.config.automation_create")}
            </Button>
          </form>

          {createdToken && (
            <div className="border-primary/30 bg-primary/5 space-y-3 rounded-lg border p-4">
              <div>
                <p className="text-sm font-medium">
                  {t("pages.config.automation_token_created")}
                </p>
                <p className="text-muted-foreground mt-1 text-xs leading-relaxed">
                  {t("pages.config.automation_token_created_hint")}
                </p>
              </div>
              <div className="flex flex-col gap-2 sm:flex-row">
                <Input
                  readOnly
                  value={createdToken}
                  aria-label={t("pages.config.automation_raw_token")}
                  className="font-mono text-xs"
                />
                <Button type="button" variant="secondary" onClick={handleCopy}>
                  {isCopied ? (
                    <IconCheck className="size-4" />
                  ) : (
                    <IconCopy className="size-4" />
                  )}
                  {isCopied
                    ? t("pages.config.automation_copied")
                    : t("pages.config.automation_copy")}
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  onClick={() => setCreatedToken(null)}
                >
                  {t("pages.config.automation_dismiss")}
                </Button>
              </div>
            </div>
          )}

          <div aria-live="polite">
            {tokensQuery.isLoading ? (
              <p className="text-muted-foreground text-sm">
                {t("labels.loading")}
              </p>
            ) : tokensQuery.isError ? (
              <p className="text-destructive text-sm">
                {t("pages.config.automation_load_error")}
              </p>
            ) : tokens.length === 0 ? (
              <p className="text-muted-foreground text-sm leading-relaxed">
                {t("pages.config.automation_empty")}
              </p>
            ) : (
              <ul className="divide-border rounded-lg border">
                {tokens.map((token) => (
                  <li
                    key={token.id}
                    className="flex flex-col gap-3 px-4 py-3 sm:flex-row sm:items-center sm:justify-between"
                  >
                    <div className="min-w-0">
                      <p className="truncate text-sm font-medium">
                        {token.name}
                      </p>
                      <TokenMetadata token={token} />
                    </div>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive self-start sm:self-auto"
                      onClick={() => setPendingRevoke(token)}
                    >
                      <IconTrash className="size-4" />
                      {t("pages.config.automation_revoke")}
                    </Button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </CardContent>
      </Card>

      <AlertDialog
        open={pendingRevoke !== null}
        onOpenChange={(open) => {
          if (!open && !revokeMutation.isPending) setPendingRevoke(null)
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t("pages.config.automation_revoke_title")}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t("pages.config.automation_revoke_description", {
                name: pendingRevoke?.name ?? "",
              })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={revokeMutation.isPending}>
              {t("common.cancel")}
            </AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={revokeMutation.isPending}
              onClick={() => {
                if (pendingRevoke) revokeMutation.mutate(pendingRevoke.id)
              }}
            >
              {revokeMutation.isPending
                ? t("common.saving")
                : t("pages.config.automation_revoke")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
