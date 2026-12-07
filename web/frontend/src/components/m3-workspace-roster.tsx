import { useAtom } from "jotai"
import * as React from "react"
import { useTranslation } from "react-i18next"

import {
  type CompitaView,
  type ObjectiveView,
  getComputeState,
  getObjective,
} from "@/api/compute"
import { Input } from "@/components/ui/input"
import { cn } from "@/lib/utils"
import { selectedCompitaAtom } from "@/store/chat"

export function M3WorkspaceRoster() {
  const { t } = useTranslation()
  const [compitas, setCompitas] = React.useState<CompitaView[]>([])
  const [objectives, setObjectives] = React.useState<
    Record<string, ObjectiveView>
  >({})
  const [selected, setSelected] = useAtom(selectedCompitaAtom)
  const [section, setSection] = React.useState<"compitas" | "goals">("compitas")
  const [query, setQuery] = React.useState("")

  React.useEffect(() => {
    let disposed = false
    const load = () =>
      getComputeState()
        .then((state) => {
          if (disposed) return
          const nextCompitas = Array.isArray(state?.compitas)
            ? state.compitas
            : []
          setCompitas(nextCompitas)
          if (
            nextCompitas.length > 0 &&
            !nextCompitas.some((compita) => compita.id === selected)
          ) {
            setSelected(nextCompitas[0].id)
          }
          void Promise.all(
            nextCompitas.map(async (compita) => {
              try {
                return [compita.id, await getObjective(compita.id)] as const
              } catch {
                return null
              }
            }),
          ).then((rows) => {
            if (disposed) return
            setObjectives(
              Object.fromEntries(
                rows
                  .filter(
                    (row): row is readonly [string, ObjectiveView] =>
                      row !== null,
                  )
                  .map(([id, objective]) => [id, objective]),
              ),
            )
          })
        })
        .catch(() => {})
    void load()
    const timer = window.setInterval(load, 10000)
    return () => {
      disposed = true
      window.clearInterval(timer)
    }
  }, [selected, setSelected])

  const filtered = compitas.filter((compita) =>
    `${compita.name} ${compita.description ?? ""}`
      .toLowerCase()
      .includes(query.trim().toLowerCase()),
  )

  return (
    <aside
      aria-label={t("m3.roster.label")}
      className="bg-background hidden w-56 shrink-0 flex-col border-r lg:flex"
    >
      <div className="border-b px-3 py-3">
        <p className="text-sm font-semibold">{t("m3.roster.title")}</p>
        <Input
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          placeholder={t("m3.roster.search")}
          aria-label={t("m3.roster.search")}
          className="mt-2 h-8"
        />
        <div aria-label={t("m3.roster.sections")} className="mt-2 flex gap-1">
          {(["compitas", "goals"] as const).map((item) => (
            <button
              key={item}
              type="button"
              className={cn(
                "flex-1 rounded-md px-2 py-1 text-xs",
                section === item
                  ? "bg-accent text-foreground"
                  : "text-muted-foreground",
              )}
              onClick={() => setSection(item)}
            >
              {t(`m3.roster.${item}`)}
            </button>
          ))}
        </div>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto p-2">
        {filtered.length === 0 ? (
          <p className="text-muted-foreground px-2 py-4 text-xs">
            {t("m3.roster.empty")}
          </p>
        ) : (
          filtered.map((compita) => {
            const objective = objectives[compita.id]?.objective
            if (section === "goals" && !objective) return null
            return (
              <button
                key={compita.id}
                type="button"
                aria-pressed={selected === compita.id}
                className={cn(
                  "mb-1 flex w-full flex-col items-start gap-1 rounded-lg px-3 py-2 text-left",
                  selected === compita.id
                    ? "bg-accent text-foreground"
                    : "hover:bg-muted/60",
                )}
                onClick={() => setSelected(compita.id)}
              >
                <span className="w-full truncate text-sm font-medium">
                  {compita.name}
                </span>
                <span className="text-muted-foreground line-clamp-1 text-xs">
                  {objective
                    ? `${objective.status} · ${objective.goal}`
                    : compita.description || t("m3.roster.idle")}
                </span>
              </button>
            )
          })
        )}
      </div>
    </aside>
  )
}
