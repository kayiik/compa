import {
  IconCheck,
  IconCpu,
  IconFileInfo,
  IconLoader2,
  IconPlus,
  IconShieldCheck,
} from "@tabler/icons-react"
import { useTranslation } from "react-i18next"

import type { BundledSkillSupportItem } from "@/api/skills"
import { Button } from "@/components/ui/button"

export function BundledSkillsPanel({
  skills,
  isLoading,
  error,
  isInstallPending,
  onInstall,
  onViewInstalled,
}: {
  skills: BundledSkillSupportItem[]
  isLoading: boolean
  error: unknown
  isInstallPending: (skill: BundledSkillSupportItem) => boolean
  onInstall: (skill: BundledSkillSupportItem) => void
  onViewInstalled: () => void
}) {
  const { t } = useTranslation()

  if (isLoading) {
    return (
      <section
        aria-labelledby="included-skills-title"
        className="border-border/50 bg-card/50 flex w-full items-center gap-3 rounded-xl border px-5 py-4 shadow-sm"
      >
        <IconLoader2 className="text-muted-foreground size-4 animate-spin" />
        <div>
          <h2 id="included-skills-title" className="text-sm font-semibold">
            {t("pages.agent.skills.bundled_title")}
          </h2>
          <p className="text-muted-foreground text-sm">
            {t("pages.agent.skills.bundled_loading")}
          </p>
        </div>
      </section>
    )
  }

  if (error) {
    return (
      <section
        aria-labelledby="included-skills-title"
        className="border-destructive/25 bg-destructive/5 w-full rounded-xl border px-5 py-4"
        role="alert"
      >
        <h2 id="included-skills-title" className="text-sm font-semibold">
          {t("pages.agent.skills.bundled_title")}
        </h2>
        <p className="text-destructive mt-1 text-sm leading-6">
          {error instanceof Error
            ? error.message
            : t("pages.agent.skills.bundled_unavailable")}
        </p>
      </section>
    )
  }

  if (skills.length === 0) return null

  return (
    <section
      aria-labelledby="included-skills-title"
      className="border-border/50 bg-card/50 w-full overflow-hidden rounded-xl border shadow-sm"
    >
      <div className="border-border/50 flex flex-col gap-1 border-b px-5 py-4 sm:flex-row sm:items-end sm:justify-between sm:px-6">
        <div>
          <h2
            id="included-skills-title"
            className="text-base font-semibold tracking-tight"
          >
            {t("pages.agent.skills.bundled_title")}
          </h2>
          <p className="text-muted-foreground mt-1 text-sm leading-6">
            {t("pages.agent.skills.bundled_description")}
          </p>
        </div>
      </div>

      <div className="divide-border/50 divide-y">
        {skills.map((skill) => {
          const installPending = isInstallPending(skill)
          const title =
            skill.name === "hardware"
              ? t("pages.agent.skills.bundled_hardware_title")
              : skill.name
          const description =
            skill.description ||
            (skill.name === "hardware"
              ? t("pages.agent.skills.bundled_hardware_description")
              : "")

          return (
            <div
              key={skill.name}
              className="flex flex-col gap-5 px-5 py-5 sm:px-6 lg:flex-row lg:items-center lg:justify-between"
            >
              <div className="flex min-w-0 gap-4">
                <div className="bg-primary/10 text-primary ring-primary/15 mt-0.5 flex size-10 shrink-0 items-center justify-center rounded-lg ring-1">
                  <IconCpu className="size-5" />
                </div>
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="text-sm font-semibold tracking-tight">
                      {title}
                    </h3>
                    <span className="bg-muted text-muted-foreground ring-border/60 inline-flex rounded-md px-2 py-0.5 text-[10px] font-semibold tracking-wider uppercase ring-1 ring-inset">
                      {t("pages.agent.skills.bundled_local")}
                    </span>
                  </div>
                  {description ? (
                    <p className="text-muted-foreground mt-1 max-w-2xl text-sm leading-6">
                      {description}
                    </p>
                  ) : null}
                  <p className="text-muted-foreground mt-3 flex max-w-2xl items-start gap-2 text-xs leading-5">
                    <IconShieldCheck className="text-primary mt-0.5 size-4 shrink-0" />
                    <span>{t("pages.agent.skills.bundled_safety")}</span>
                  </p>
                </div>
              </div>

              <div className="flex shrink-0 flex-col gap-2 sm:flex-row lg:flex-col lg:items-stretch">
                {skill.installed ? (
                  <>
                    <Button variant="secondary" disabled>
                      <IconCheck className="size-4" />
                      {t("pages.agent.skills.bundled_installed")}
                    </Button>
                    <Button variant="outline" onClick={onViewInstalled}>
                      <IconFileInfo className="size-4" />
                      {t("pages.agent.skills.bundled_view_installed")}
                    </Button>
                  </>
                ) : (
                  <Button
                    disabled={installPending}
                    onClick={() => onInstall(skill)}
                  >
                    {installPending ? (
                      <IconLoader2 className="size-4 animate-spin" />
                    ) : (
                      <IconPlus className="size-4" />
                    )}
                    {installPending
                      ? t("pages.agent.skills.bundled_installing")
                      : t("pages.agent.skills.bundled_install_action")}
                  </Button>
                )}
              </div>
            </div>
          )
        })}
      </div>
    </section>
  )
}
