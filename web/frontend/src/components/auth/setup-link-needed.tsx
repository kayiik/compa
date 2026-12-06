import { useTranslation } from "react-i18next"

import { AuthShell } from "@/components/auth/auth-shell"

export function SetupLinkNeeded() {
  const { t } = useTranslation()
  return (
    <AuthShell
      title={t("launcherSetup.linkNeeded.title")}
      description={t("launcherSetup.linkNeeded.description")}
    >
      <ul className="text-muted-foreground list-disc space-y-2 pl-5 text-sm">
        <li>{t("launcherSetup.linkNeeded.tray")}</li>
        <li>{t("launcherSetup.linkNeeded.terminal")}</li>
      </ul>
      <a
        href="/launcher-login"
        className="text-primary mt-4 inline-block text-sm font-medium underline-offset-4 hover:underline"
      >
        {t("launcherSetup.linkNeeded.signIn")}
      </a>
    </AuthShell>
  )
}
