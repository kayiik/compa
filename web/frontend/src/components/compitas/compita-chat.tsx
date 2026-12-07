import * as React from "react"
import { useTranslation } from "react-i18next"

import {
  type Approval,
  type ChatMessage,
  type ObjectiveView,
  decideApproval,
  getApprovals,
  getCompitaChat,
  getObjective,
  objectiveAction,
  sendCompitaMessage,
  startObjective,
} from "@/api/compute"
import { CompitaAutomation } from "@/components/compitas/compita-automation"
import { CompitaConnections } from "@/components/compitas/compita-connections"
import { useCompitaLive } from "@/components/compitas/live"
import { LiveBrowser } from "@/components/compitas/live-browser"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { cn } from "@/lib/utils"

type CompitaTab = "chat" | "computer" | "tasks" | "memory" | "setup"

/** Direct chat with one Compita. Each Compita keeps its own history. */
export function CompitaChat({
  id,
  name,
  browser,
}: {
  id: string
  name: string
  browser?: boolean
}) {
  const { t } = useTranslation()
  const [tab, setTab] = React.useState<CompitaTab>("chat")
  const [messages, setMessages] = React.useState<ChatMessage[]>([])
  const [draft, setDraft] = React.useState("")
  const [busy, setBusy] = React.useState(false)
  const [objective, setObjective] = React.useState<ObjectiveView | null>(null)
  const [approvals, setApprovals] = React.useState<Approval[]>([])
  const [goal, setGoal] = React.useState("")
  const [objectiveError, setObjectiveError] = React.useState("")
  const endRef = React.useRef<HTMLDivElement>(null)

  React.useEffect(() => {
    const load = () => {
      void getObjective(id).then(setObjective, () => setObjective(null))
      void getApprovals(id).then(setApprovals, () => setApprovals([]))
    }
    load()
    const timer = window.setInterval(load, 3000)
    return () => window.clearInterval(timer)
  }, [id])

  const answer = async (approvalId: string, approved: boolean) => {
    try {
      await decideApproval(approvalId, approved)
    } catch {
      // Already answered or gone; the next poll shows the truth.
    }
    setApprovals(await getApprovals(id).catch(() => []))
  }

  const act = async (run: () => Promise<ObjectiveView>) => {
    try {
      setObjective(await run())
      setObjectiveError("")
    } catch (error) {
      setObjectiveError(error instanceof Error ? error.message : String(error))
    }
  }
  const obj = objective?.objective

  React.useEffect(() => {
    void getCompitaChat(id).then(setMessages, () => setMessages([]))
  }, [id])

  React.useEffect(() => {
    if (busy) return
    const timer = window.setInterval(() => {
      void getCompitaChat(id).then(setMessages, () => {})
    }, 5000)
    return () => window.clearInterval(timer)
  }, [id, busy])

  const refreshChat = React.useCallback(() => {
    void getCompitaChat(id).then(setMessages, () => {})
  }, [id])
  const live = useCompitaLive(id, refreshChat)

  React.useEffect(() => {
    endRef.current?.scrollIntoView?.({ block: "end" })
  }, [messages, busy, live.text, live.tools.length])

  const send = async () => {
    const text = draft.trim()
    if (!text || busy) return
    setDraft("")
    setBusy(true)
    setMessages((current) => [
      ...current,
      { role: "user", text, at: new Date().toISOString() },
    ])
    try {
      const reply = await sendCompitaMessage(id, text)
      setMessages((current) => [...current, reply])
    } catch (error) {
      setMessages((current) => [
        ...current,
        {
          role: "compita",
          text: error instanceof Error ? error.message : String(error),
          error: true,
          at: new Date().toISOString(),
        },
      ])
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex flex-col gap-2 rounded-md border p-3">
      <h3 className="text-sm font-medium">
        {t("compitas.chatWith", { name })}
      </h3>
      <div
        role="tablist"
        aria-label={t("m3.compitaTabs.label")}
        className="flex overflow-x-auto border-b"
      >
        {(["chat", "computer", "tasks", "memory", "setup"] as const).map(
          (item) => (
            <button
              key={item}
              type="button"
              role="tab"
              aria-selected={tab === item}
              className={cn(
                "border-b-2 px-3 py-2 text-xs",
                tab === item
                  ? "text-foreground border-violet-500"
                  : "text-muted-foreground border-transparent",
              )}
              onClick={() => setTab(item)}
            >
              {t(`m3.compitaTabs.${item}`)}
            </button>
          ),
        )}
      </div>

      {tab === "chat" && (
        <>
          <div className="flex flex-col gap-2 rounded-md border p-2 text-sm">
            <div className="flex items-center justify-between gap-2">
              <span className="font-medium">
                {t("compitas.objectiveTitle")}
              </span>
              {obj && (
                <span className="text-muted-foreground">
                  {t(
                    `compitas.objectiveStatus${obj.status[0].toUpperCase()}${obj.status.slice(1)}`,
                  )}
                  {" · "}
                  {t("compitas.objectiveProgress", {
                    turns: obj.turns,
                    max: obj.max_turns,
                  })}
                </span>
              )}
            </div>
            {obj && <div className="whitespace-pre-wrap">{obj.goal}</div>}
            {approvals.map((approval) => (
              <div
                key={approval.id}
                className="flex flex-col gap-2 rounded-md border border-amber-500 p-2"
              >
                <div className="font-medium">
                  {t("compitas.approvalWaiting")}
                </div>
                <pre className="max-h-40 overflow-auto text-xs whitespace-pre-wrap">
                  {approval.summary}
                </pre>
                <div className="flex gap-2">
                  <Button
                    size="sm"
                    onClick={() => void answer(approval.id, true)}
                  >
                    {t("compitas.approve")}
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => void answer(approval.id, false)}
                  >
                    {t("compitas.deny")}
                  </Button>
                </div>
              </div>
            ))}
          </div>
          <div className="flex max-h-96 min-h-32 flex-col gap-2 overflow-y-auto text-sm">
            {messages.map((message, index) => (
              <div
                key={index}
                className={
                  message.role === "user"
                    ? "bg-muted self-end rounded-md px-3 py-2"
                    : message.role === "peer" ||
                        message.role === "objective" ||
                        message.role === "approval"
                      ? "text-muted-foreground self-start rounded-md border border-dashed px-3 py-2"
                      : message.error
                        ? "text-destructive self-start whitespace-pre-wrap"
                        : "self-start whitespace-pre-wrap"
                }
              >
                {message.text}
              </div>
            ))}
            {live.active && (live.text || live.tools.length > 0) && (
              <div className="flex flex-col gap-1 self-start">
                {live.tools.map((tool, index) => (
                  <div key={index} className="text-muted-foreground text-xs">
                    {tool.state === "start"
                      ? "▶"
                      : tool.state === "error"
                        ? "✗"
                        : "✓"}{" "}
                    {tool.tool}
                    {tool.detail ? `: ${tool.detail}` : ""}
                  </div>
                ))}
                {live.text && (
                  <div className="whitespace-pre-wrap">
                    {live.text}
                    <span className="animate-pulse">▍</span>
                  </div>
                )}
              </div>
            )}
            {busy && !(live.active && (live.text || live.tools.length > 0)) && (
              <div className="text-muted-foreground">
                {t("compitas.thinking")}
              </div>
            )}
            <div ref={endRef} />
          </div>
          <form
            className="flex gap-2"
            onSubmit={(event) => {
              event.preventDefault()
              void send()
            }}
          >
            <Input
              value={draft}
              onChange={(event) => setDraft(event.target.value)}
              placeholder={t("compitas.messagePlaceholder")}
            />
            <Button type="submit" disabled={busy || !draft.trim()}>
              {t("compitas.send")}
            </Button>
          </form>
        </>
      )}

      {tab === "computer" && (
        <div className="space-y-2">
          {browser ? (
            <LiveBrowser id={id} />
          ) : (
            <p className="text-muted-foreground text-xs">
              {t("m3.compitaComputer.browserOff")}
            </p>
          )}
        </div>
      )}

      {tab === "tasks" && (
        <div className="space-y-2">
          <CompitaAutomation id={id} />
          {obj && (
            <div className="rounded-md border p-2 text-sm">
              <p className="font-medium">{obj.goal}</p>
              <p className="text-muted-foreground mt-1 text-xs">
                {obj.status} · {obj.turns}/{obj.max_turns}
              </p>
              {(obj.summary || obj.reason || obj.note) && (
                <p className="text-muted-foreground mt-1 text-xs whitespace-pre-wrap">
                  {obj.summary || obj.reason || obj.note}
                </p>
              )}
              {["active", "paused", "blocked", "exhausted"].includes(
                obj.status,
              ) && (
                <div className="mt-2 flex gap-2">
                  {obj.status === "active" ? (
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() =>
                        void act(() => objectiveAction(id, "pause"))
                      }
                    >
                      {t("compitas.objectivePause")}
                    </Button>
                  ) : (
                    <Button
                      size="sm"
                      onClick={() =>
                        void act(() => objectiveAction(id, "resume"))
                      }
                    >
                      {t("compitas.objectiveResume")}
                    </Button>
                  )}
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => void act(() => objectiveAction(id, "stop"))}
                  >
                    {t("compitas.objectiveStop")}
                  </Button>
                </div>
              )}
            </div>
          )}
          {(!obj || ["done", "stopped"].includes(obj.status)) && (
            <form
              className="flex gap-2"
              onSubmit={(event) => {
                event.preventDefault()
                if (!goal.trim()) return
                void act(() => startObjective(id, goal.trim())).then(() =>
                  setGoal(""),
                )
              }}
            >
              <Input
                value={goal}
                onChange={(event) => setGoal(event.target.value)}
                placeholder={t("compitas.objectivePlaceholder")}
              />
              <Button type="submit" disabled={!goal.trim()}>
                {t("compitas.objectiveStart")}
              </Button>
            </form>
          )}
          {objectiveError && (
            <div className="text-destructive">{objectiveError}</div>
          )}
        </div>
      )}

      {tab === "memory" && (
        <div className="text-muted-foreground rounded-md border p-3 text-xs">
          {t("m3.compitaMemory.notice")}
        </div>
      )}

      {tab === "setup" && <CompitaConnections id={id} />}
    </div>
  )
}
