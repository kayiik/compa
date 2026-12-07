import { useAtomValue } from "jotai"
import * as React from "react"
import { useTranslation } from "react-i18next"

import {
  type Approval,
  type CompitaArtifact,
  type CompitaView,
  type MemoryView,
  type ObjectiveView,
  getApprovals,
  getCompitaArtifacts,
  getComputeState,
  getMemories,
  getObjective,
} from "@/api/compute"
import { LiveBrowser } from "@/components/compitas/live-browser"
import { cn } from "@/lib/utils"
import { selectedCompitaAtom } from "@/store/chat"

type InspectorTab = "overview" | "computer" | "tasks" | "memory" | "setup"

export function M3ComputerInspector() {
  const { t } = useTranslation()
  const selected = useAtomValue(selectedCompitaAtom)
  const [compita, setCompita] = React.useState<CompitaView | null>(null)
  const [objective, setObjective] = React.useState<ObjectiveView | null>(null)
  const [approvals, setApprovals] = React.useState<Approval[]>([])
  const [artifacts, setArtifacts] = React.useState<CompitaArtifact[]>([])
  const [memories, setMemories] = React.useState<MemoryView[]>([])
  const [tab, setTab] = React.useState<InspectorTab>("overview")

  React.useEffect(() => {
    let disposed = false
    setObjective(null)
    setApprovals([])
    setArtifacts([])
    setMemories([])
    setTab("overview")
    if (!selected) {
      setCompita(null)
      return
    }
    const load = () => {
      void getComputeState()
        .then((state) => {
          if (!disposed) {
            const nextCompitas = Array.isArray(state?.compitas)
              ? state.compitas
              : []
            setCompita(
              nextCompitas.find((item) => item.id === selected) ?? null,
            )
          }
        })
        .catch(() => {})
      void getObjective(selected)
        .then((value) => {
          if (!disposed) setObjective(value)
        })
        .catch(() => {})
      void getApprovals(selected)
        .then((value) => {
          if (!disposed) setApprovals(value)
        })
        .catch(() => {})
      void getCompitaArtifacts(selected)
        .then((value) => {
          if (!disposed) setArtifacts(value)
        })
        .catch(() => {})
      void getMemories(`compita:${selected}`)
        .then((value) => {
          if (!disposed) setMemories(value)
        })
        .catch(() => {})
    }
    load()
    const timer = window.setInterval(load, 10000)
    return () => {
      disposed = true
      window.clearInterval(timer)
    }
  }, [selected])

  const tabs: InspectorTab[] = [
    "overview",
    "computer",
    "tasks",
    "memory",
    "setup",
  ]

  return (
    <aside
      aria-label={t("m3.inspector.label")}
      className="bg-background hidden w-80 shrink-0 flex-col border-l xl:flex"
    >
      <div className="border-b px-3 py-3">
        <p className="text-sm font-semibold">
          {compita?.name ?? t("m3.inspector.emptyTitle")}
        </p>
      </div>
      {compita ? (
        <>
          <div
            role="tablist"
            aria-label={t("m3.inspector.tabsLabel")}
            className="flex overflow-x-auto border-b px-2"
          >
            {tabs.map((item) => (
              <button
                key={item}
                type="button"
                role="tab"
                aria-selected={tab === item}
                className={cn(
                  "shrink-0 border-b-2 px-2 py-2 text-xs",
                  tab === item
                    ? "text-foreground border-violet-500"
                    : "text-muted-foreground border-transparent",
                )}
                onClick={() => setTab(item)}
              >
                {t(`m3.inspector.${item}`)}
              </button>
            ))}
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto p-3">
            {tab === "overview" && (
              <div className="space-y-3 text-sm">
                <p>{compita.description || t("m3.inspector.noDescription")}</p>
                <dl className="grid grid-cols-2 gap-2 text-xs">
                  <div>
                    <dt className="text-muted-foreground">
                      {t("m3.inspector.isolation")}
                    </dt>
                    <dd>{compita.isolation}</dd>
                  </div>
                  <div>
                    <dt className="text-muted-foreground">
                      {t("m3.inspector.approvals")}
                    </dt>
                    <dd>{compita.approvals ?? "careful"}</dd>
                  </div>
                </dl>
              </div>
            )}
            {tab === "computer" && (
              <div className="space-y-3">
                {compita.browser ? (
                  <LiveBrowser id={compita.id} />
                ) : (
                  <p className="text-muted-foreground text-xs">
                    {t("m3.inspector.browserOff")}
                  </p>
                )}
                <div className="space-y-1">
                  <p className="text-xs font-medium">
                    {t("m3.inspector.files")}
                  </p>
                  {artifacts.length === 0 ? (
                    <p className="text-muted-foreground text-xs">
                      {t("m3.inspector.noFiles")}
                    </p>
                  ) : (
                    artifacts.slice(0, 30).map((artifact) => (
                      <div
                        key={artifact.receipt_id}
                        className="border-border/60 rounded-md border px-2 py-1.5 text-xs"
                      >
                        <p className="truncate font-mono">{artifact.path}</p>
                        <p className="text-muted-foreground">
                          r{artifact.revision} · {artifact.size} bytes
                        </p>
                      </div>
                    ))
                  )}
                </div>
              </div>
            )}
            {tab === "tasks" && (
              <div className="space-y-3 text-xs">
                <p className="font-medium">{t("m3.inspector.objective")}</p>
                {objective?.objective ? (
                  <div className="border-border/60 rounded-md border p-2">
                    <p>{objective.objective.goal}</p>
                    <p className="text-muted-foreground mt-1">
                      {objective.objective.status} · {objective.objective.turns}
                      /{objective.objective.max_turns}
                    </p>
                  </div>
                ) : (
                  <p className="text-muted-foreground">
                    {t("m3.inspector.noObjective")}
                  </p>
                )}
                <p className="font-medium">{t("m3.inspector.approvals")}</p>
                {approvals.length === 0 ? (
                  <p className="text-muted-foreground">
                    {t("m3.inspector.noApprovals")}
                  </p>
                ) : (
                  approvals.map((approval) => (
                    <div
                      key={approval.id}
                      className="border-border/60 rounded-md border p-2"
                    >
                      {approval.summary}
                    </div>
                  ))
                )}
              </div>
            )}
            {tab === "memory" && (
              <div className="space-y-2 text-xs">
                {memories.length === 0 ? (
                  <p className="text-muted-foreground">
                    {t("m3.inspector.noMemory")}
                  </p>
                ) : (
                  memories.map((memory) => (
                    <div
                      key={memory.id}
                      className="border-border/60 rounded-md border p-2"
                    >
                      <p>{memory.fact}</p>
                      {memory.provenance && (
                        <p className="text-muted-foreground mt-1">
                          {memory.provenance}
                        </p>
                      )}
                    </div>
                  ))
                )}
              </div>
            )}
            {tab === "setup" && (
              <div className="space-y-2 text-xs">
                <p>
                  <span className="text-muted-foreground">
                    {t("m3.inspector.compute")}:
                  </span>{" "}
                  {compita.compute_id}
                </p>
                <p>
                  <span className="text-muted-foreground">
                    {t("m3.inspector.model")}:
                  </span>{" "}
                  {compita.model_route || t("m3.inspector.defaultModel")}
                </p>
              </div>
            )}
          </div>
        </>
      ) : (
        <div className="text-muted-foreground p-3 text-xs">
          {t("m3.inspector.selectCompita")}
        </div>
      )}
    </aside>
  )
}
