import { useEffect, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"

import { launcherFetch } from "@/api/http"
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
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { Input } from "@/components/ui/input"

async function maintenancePost(path: string, body: unknown = {}) {
  const response = await launcherFetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  })
  const data = await response.json().catch(() => null)
  if (!response.ok) {
    const message =
      data && typeof data.error === "string"
        ? data.error
        : `Maintenance request failed (${response.status})`
    throw new Error(message)
  }
  return data as Record<string, unknown>
}

export function DesktopMaintenanceSection() {
  const { t } = useTranslation()
  const [busy, setBusy] = useState("")
  const [restoreArchive, setRestoreArchive] = useState("")
  const [preview, setPreview] = useState("")
  const [backupResult, setBackupResult] = useState("")
  const [updateStatus, setUpdateStatus] = useState("idle")
  const [updateVersion, setUpdateVersion] = useState("")
  const [restartRequired, setRestartRequired] = useState(false)

  const refreshUpdateStatus = async () => {
    try {
      const response = await launcherFetch("/api/update/status")
      const data = await response.json()
      if (response.ok) {
        setUpdateStatus(String(data.status ?? "idle"))
        setUpdateVersion(String(data.installed_version ?? ""))
        setRestartRequired(data.restart_required === true)
      }
    } catch {
      // Status is advisory; maintenance actions remain available.
    }
  }

  useEffect(() => {
    void refreshUpdateStatus()
  }, [])

  const runBackup = async () => {
    setBusy("backup")
    try {
      const data = await maintenancePost("/api/desktop/backup")
      const path = String(data.path ?? "")
      const sha256 = String(data.sha256 ?? "")
      setBackupResult(`${path}${sha256 ? `\nSHA-256 ${sha256}` : ""}`)
      toast.success(t("m5.desktop.backupSuccess"))
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : t("m5.desktop.error"),
      )
    } finally {
      setBusy("")
    }
  }

  const runRestore = async () => {
    if (!restoreArchive.trim()) {
      toast.error(t("m5.desktop.restoreRequired"))
      return
    }
    setBusy("restore")
    try {
      const data = await maintenancePost("/api/desktop/restore", {
        archive: restoreArchive.trim(),
      })
      toast.success(t("m5.desktop.restoreSuccess"))
      if (
        data.setup_required === true &&
        typeof data.setup_token === "string"
      ) {
        window.location.assign(
          `/launcher-setup?token=${encodeURIComponent(data.setup_token)}`,
        )
      } else {
        window.location.assign("/")
      }
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : t("m5.desktop.error"),
      )
    } finally {
      setBusy("")
    }
  }

  const runDiagnosticsPreview = async () => {
    setBusy("preview")
    try {
      const data = await maintenancePost("/api/desktop/diagnostics/preview", {})
      setPreview(JSON.stringify(data.preview ?? {}, null, 2))
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : t("m5.desktop.error"),
      )
    } finally {
      setBusy("")
    }
  }

  const runDiagnosticsExport = async () => {
    setBusy("export")
    try {
      const data = await maintenancePost("/api/desktop/diagnostics/export", {})
      toast.success(
        `${t("m5.desktop.exportSuccess")}: ${String(data.path ?? "")}`,
      )
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : t("m5.desktop.error"),
      )
    } finally {
      setBusy("")
    }
  }

  const runDeleteData = async () => {
    setBusy("delete")
    try {
      const data = await maintenancePost("/api/desktop/delete-data", {
        confirm: "DELETE",
      })
      toast.success(t("m5.desktop.deleteSuccess"))
      if (
        data.setup_required === true &&
        typeof data.setup_token === "string"
      ) {
        window.location.assign(
          `/launcher-setup?token=${encodeURIComponent(data.setup_token)}`,
        )
      } else {
        window.location.assign("/")
      }
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : t("m5.desktop.error"),
      )
    } finally {
      setBusy("")
    }
  }

  const runUpdate = async () => {
    setBusy("update")
    try {
      const data = await maintenancePost("/api/update", {})
      toast.success(String(data.message ?? t("m5.desktop.updateSuccess")))
      await refreshUpdateStatus()
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : t("m5.desktop.error"),
      )
    } finally {
      setBusy("")
    }
  }

  return (
    <Card size="sm">
      <CardHeader className="border-border border-b">
        <CardTitle>{t("m5.desktop.title")}</CardTitle>
        <CardDescription>{t("m5.desktop.description")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4 pt-4">
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            variant="outline"
            disabled={busy !== ""}
            onClick={() => void runBackup()}
          >
            {busy === "backup"
              ? t("m5.desktop.creating")
              : t("m5.desktop.backup")}
          </Button>
          <Button
            type="button"
            variant="outline"
            disabled={busy !== ""}
            onClick={() => void runDiagnosticsPreview()}
          >
            {t("m5.desktop.preview")}
          </Button>
          <Button
            type="button"
            variant="outline"
            disabled={busy !== ""}
            onClick={() => void runDiagnosticsExport()}
          >
            {t("m5.desktop.export")}
          </Button>
        </div>

        {backupResult && (
          <pre className="bg-muted text-muted-foreground max-h-32 overflow-auto rounded-md p-3 text-xs whitespace-pre-wrap">
            {backupResult}
          </pre>
        )}

        {preview && (
          <pre className="bg-muted text-muted-foreground max-h-64 overflow-auto rounded-md p-3 text-xs whitespace-pre-wrap">
            {preview}
          </pre>
        )}

        <div className="flex flex-col gap-2 sm:flex-row">
          <Input
            value={restoreArchive}
            onChange={(event) => setRestoreArchive(event.target.value)}
            placeholder={t("m5.desktop.restorePlaceholder")}
            disabled={busy !== ""}
          />
          <Button
            type="button"
            variant="outline"
            disabled={busy !== ""}
            onClick={() => void runRestore()}
          >
            {t("m5.desktop.restore")}
          </Button>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            disabled={busy !== "" || updateStatus === "running"}
            onClick={() => void runUpdate()}
          >
            {updateStatus === "running"
              ? t("m5.desktop.updating")
              : t("m5.desktop.update")}
          </Button>
          <span className="text-muted-foreground text-xs">
            {restartRequired
              ? t("m5.desktop.restartRequired", { version: updateVersion })
              : t("m5.desktop.updateIdle")}
          </span>
        </div>

        <AlertDialog>
          <AlertDialogTrigger asChild>
            <Button type="button" variant="destructive" disabled={busy !== ""}>
              {t("m5.desktop.delete")}
            </Button>
          </AlertDialogTrigger>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>
                {t("m5.desktop.deleteConfirmTitle")}
              </AlertDialogTitle>
              <AlertDialogDescription>
                {t("m5.desktop.deleteConfirmDescription")}
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{t("m5.desktop.cancel")}</AlertDialogCancel>
              <AlertDialogAction onClick={() => void runDeleteData()}>
                {t("m5.desktop.delete")}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </CardContent>
    </Card>
  )
}
