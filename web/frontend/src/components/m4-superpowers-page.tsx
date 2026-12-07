import * as React from "react"
import { useTranslation } from "react-i18next"

import {
  type M4Connector,
  type M4Onboarding,
  type M4Playbook,
  type M4Room,
  type M4Routine,
  type M4Template,
  archiveM4Room,
  configureM4Connector,
  createM4Playbook,
  createM4Room,
  getM4Connectors,
  getM4Onboarding,
  getM4Playbooks,
  getM4Rooms,
  getM4Routines,
  getM4Templates,
  installM4Template,
  restoreM4Room,
  runM4Playbook,
  saveM4Chat,
  setM4RoutineEnabled,
  verifyM4Onboarding,
} from "@/api/m4"
import { PageHeader } from "@/components/page-header"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { cn } from "@/lib/utils"

type M4Tab = "rooms" | "templates" | "playbooks" | "connectors" | "onboarding"

export function M4SuperpowersPage() {
  const { t } = useTranslation()
  const [tab, setTab] = React.useState<M4Tab>("rooms")
  const [rooms, setRooms] = React.useState<M4Room[]>([])
  const [playbooks, setPlaybooks] = React.useState<M4Playbook[]>([])
  const [templates, setTemplates] = React.useState<M4Template[]>([])
  const [routines, setRoutines] = React.useState<M4Routine[]>([])
  const [connectors, setConnectors] = React.useState<M4Connector[]>([])
  const [onboarding, setOnboarding] = React.useState<M4Onboarding | null>(null)
  const [error, setError] = React.useState("")

  const [roomName, setRoomName] = React.useState("")
  const [roomLead, setRoomLead] = React.useState("")
  const [roomMembers, setRoomMembers] = React.useState("")
  const [playbookName, setPlaybookName] = React.useState("")
  const [savedChatName, setSavedChatName] = React.useState("")
  const [savedChat, setSavedChat] = React.useState("")
  const [saveRoutine, setSaveRoutine] = React.useState(false)
  const [verifyTarget, setVerifyTarget] = React.useState("")
  const [verifyResult, setVerifyResult] = React.useState("")
  const [connectorCompita, setConnectorCompita] = React.useState("")
  const [connectorToken, setConnectorToken] = React.useState("")
  const [playbookWorker, setPlaybookWorker] = React.useState("")
  const [playbookReviewer, setPlaybookReviewer] = React.useState("")

  const refresh = React.useCallback(async () => {
    try {
      const [
        roomData,
        playbookData,
        templateData,
        routineData,
        connectorData,
        onboardingData,
      ] = await Promise.all([
        getM4Rooms(),
        getM4Playbooks(),
        getM4Templates(),
        getM4Routines(),
        getM4Connectors(),
        getM4Onboarding(),
      ])
      setRooms(Array.isArray(roomData?.rooms) ? roomData.rooms : [])
      setPlaybooks(
        Array.isArray(playbookData?.playbooks) ? playbookData.playbooks : [],
      )
      setTemplates(
        Array.isArray(templateData?.templates) ? templateData.templates : [],
      )
      setRoutines(
        Array.isArray(routineData?.routines) ? routineData.routines : [],
      )
      setConnectors(
        Array.isArray(connectorData?.connectors)
          ? connectorData.connectors
          : [],
      )
      setOnboarding(onboardingData ?? null)
      setError("")
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause))
    }
  }, [])

  React.useEffect(() => {
    void refresh()
  }, [refresh])

  const run = async (operation: () => Promise<unknown>) => {
    try {
      await operation()
      setError("")
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : String(cause))
    }
  }

  const tabs: Array<{ id: M4Tab; label: string }> = [
    { id: "rooms", label: t("m4.tabs.rooms") },
    { id: "templates", label: t("m4.tabs.templates") },
    { id: "playbooks", label: t("m4.tabs.playbooks") },
    { id: "connectors", label: t("m4.tabs.connectors") },
    { id: "onboarding", label: t("m4.tabs.onboarding") },
  ]

  return (
    <div className="flex h-full flex-col">
      <PageHeader title={t("m4.title")} />
      <div
        role="tablist"
        aria-label={t("m4.tabsLabel")}
        className="flex overflow-x-auto border-b px-4"
      >
        {tabs.map((item) => (
          <button
            key={item.id}
            type="button"
            role="tab"
            aria-selected={tab === item.id}
            className={cn(
              "shrink-0 border-b-2 px-3 py-2 text-sm",
              tab === item.id
                ? "text-foreground border-violet-500"
                : "text-muted-foreground border-transparent",
            )}
            onClick={() => setTab(item.id)}
          >
            {item.label}
          </button>
        ))}
      </div>
      {error && (
        <p role="alert" className="text-destructive px-4 pt-3 text-sm">
          {error}
        </p>
      )}
      <div className="min-h-0 flex-1 overflow-y-auto p-4 md:p-6">
        {tab === "rooms" && (
          <div className="mx-auto max-w-5xl space-y-4">
            <div className="grid gap-2 md:grid-cols-[1fr_1fr_2fr_auto]">
              <Input
                value={roomName}
                onChange={(event) => setRoomName(event.target.value)}
                placeholder={t("m4.rooms.name")}
                aria-label={t("m4.rooms.name")}
              />
              <Input
                value={roomLead}
                onChange={(event) => setRoomLead(event.target.value)}
                placeholder={t("m4.rooms.lead")}
                aria-label={t("m4.rooms.lead")}
              />
              <Input
                value={roomMembers}
                onChange={(event) => setRoomMembers(event.target.value)}
                placeholder={t("m4.rooms.members")}
                aria-label={t("m4.rooms.members")}
              />
              <Button
                disabled={!roomName.trim() || !roomLead.trim()}
                onClick={() =>
                  void run(() =>
                    createM4Room(
                      roomName.trim(),
                      roomLead.trim(),
                      roomMembers
                        .split(",")
                        .map((member) => member.trim())
                        .filter(Boolean),
                    ),
                  )
                }
              >
                {t("m4.rooms.create")}
              </Button>
            </div>
            {rooms.length === 0 ? (
              <p className="text-muted-foreground text-sm">
                {t("m4.rooms.empty")}
              </p>
            ) : (
              <div className="grid gap-3 md:grid-cols-2">
                {rooms.map((room) => (
                  <div
                    key={room.room_id}
                    className="rounded-lg border p-3 text-sm"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <strong>{room.name}</strong>
                      <span className="text-muted-foreground text-xs">
                        {room.status}
                      </span>
                    </div>
                    <p className="text-muted-foreground mt-1 text-xs">
                      {t("m4.rooms.leadLabel")}: {room.lead_compita_id}
                    </p>
                    <div className="mt-3 flex gap-2">
                      {room.status === "active" ? (
                        <Button
                          size="sm"
                          variant="outline"
                          onClick={() =>
                            void run(() => archiveM4Room(room.room_id))
                          }
                        >
                          {t("m4.rooms.archive")}
                        </Button>
                      ) : (
                        <Button
                          size="sm"
                          variant="outline"
                          onClick={() =>
                            void run(() => restoreM4Room(room.room_id))
                          }
                        >
                          {t("m4.rooms.restore")}
                        </Button>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}

        {tab === "templates" && (
          <div className="mx-auto grid max-w-5xl gap-3 md:grid-cols-2">
            {templates.map((template) => (
              <div key={template.id} className="rounded-lg border p-4">
                <h3 className="font-medium">{template.name}</h3>
                <p className="text-muted-foreground mt-1 text-sm">
                  {template.description}
                </p>
                <div className="mt-4 flex flex-wrap gap-2">
                  <Button
                    size="sm"
                    onClick={() =>
                      void run(() => installM4Template(template.id))
                    }
                  >
                    {t("m4.templates.install")}
                  </Button>
                </div>
              </div>
            ))}
            <div className="rounded-lg border p-4 md:col-span-2">
              <h3 className="font-medium">{t("m4.templates.saveChat")}</h3>
              <div className="mt-3 grid gap-2 md:grid-cols-[1fr_2fr_auto]">
                <Input
                  value={savedChatName}
                  onChange={(event) => setSavedChatName(event.target.value)}
                  placeholder={t("m4.templates.name")}
                  aria-label={t("m4.templates.name")}
                />
                <Input
                  value={savedChat}
                  onChange={(event) => setSavedChat(event.target.value)}
                  placeholder={t("m4.templates.chat")}
                  aria-label={t("m4.templates.chat")}
                />
                <label className="flex items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    checked={saveRoutine}
                    onChange={(event) => setSaveRoutine(event.target.checked)}
                  />
                  {t("m4.templates.routine")}
                </label>
              </div>
              <Button
                className="mt-3"
                size="sm"
                disabled={!savedChatName.trim() || !savedChat.trim()}
                onClick={() =>
                  void run(() =>
                    saveM4Chat(
                      savedChatName.trim(),
                      savedChat.trim(),
                      saveRoutine,
                    ),
                  )
                }
              >
                {t("m4.templates.save")}
              </Button>
              {routines.length > 0 && (
                <div className="mt-4 space-y-2">
                  {routines.map((routine) => (
                    <div
                      key={routine.routine_id}
                      className="flex items-center justify-between rounded-md border px-3 py-2 text-sm"
                    >
                      <span>
                        {routine.name} · v{routine.skill_version}
                      </span>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() =>
                          void run(() =>
                            setM4RoutineEnabled(
                              routine.routine_id,
                              !routine.enabled,
                            ),
                          )
                        }
                      >
                        {routine.enabled
                          ? t("m4.templates.disable")
                          : t("m4.templates.enable")}
                      </Button>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}

        {tab === "playbooks" && (
          <div className="mx-auto max-w-5xl space-y-4">
            <div className="grid gap-2 md:grid-cols-[2fr_1fr_1fr_auto]">
              <Input
                value={playbookName}
                onChange={(event) => setPlaybookName(event.target.value)}
                placeholder={t("m4.playbooks.name")}
                aria-label={t("m4.playbooks.name")}
              />
              <Input
                value={playbookWorker}
                onChange={(event) => setPlaybookWorker(event.target.value)}
                placeholder={t("m4.playbooks.worker")}
                aria-label={t("m4.playbooks.worker")}
              />
              <Input
                value={playbookReviewer}
                onChange={(event) => setPlaybookReviewer(event.target.value)}
                placeholder={t("m4.playbooks.reviewer")}
                aria-label={t("m4.playbooks.reviewer")}
              />
              <Button
                disabled={
                  !playbookName.trim() ||
                  !playbookWorker.trim() ||
                  !playbookReviewer.trim()
                }
                onClick={() =>
                  void run(() =>
                    createM4Playbook(playbookName.trim(), [
                      {
                        type: "compita",
                        compita_id: playbookWorker.trim(),
                        prompt: "Do the work",
                      },
                      {
                        type: "reviewer",
                        compita_id: playbookReviewer.trim(),
                        prompt: "Review the work",
                      },
                      { type: "approval", prompt: "Owner approval" },
                      { type: "artifact", artifact: "result.md" },
                    ]),
                  )
                }
              >
                {t("m4.playbooks.create")}
              </Button>
            </div>
            {playbooks.length === 0 ? (
              <p className="text-muted-foreground text-sm">
                {t("m4.playbooks.empty")}
              </p>
            ) : (
              <div className="grid gap-3 md:grid-cols-2">
                {playbooks.map((playbook) => (
                  <div
                    key={playbook.playbook_id}
                    className="rounded-lg border p-4"
                  >
                    <strong>{playbook.name}</strong>
                    <p className="text-muted-foreground mt-1 text-xs">
                      v{playbook.version} ·{" "}
                      {t("m4.playbooks.steps", {
                        count: playbook.steps.length,
                      })}
                    </p>
                    <Button
                      className="mt-3"
                      size="sm"
                      variant="outline"
                      onClick={() =>
                        void run(() => runM4Playbook(playbook.playbook_id))
                      }
                    >
                      {t("m4.playbooks.run")}
                    </Button>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}

        {tab === "connectors" && (
          <div className="mx-auto max-w-5xl space-y-4">
            <div className="grid gap-2 md:grid-cols-2">
              <Input
                value={connectorCompita}
                onChange={(event) => setConnectorCompita(event.target.value)}
                placeholder={t("m4.connectors.compita")}
                aria-label={t("m4.connectors.compita")}
              />
              <Input
                type="password"
                autoComplete="off"
                value={connectorToken}
                onChange={(event) => setConnectorToken(event.target.value)}
                placeholder={t("m4.connectors.token")}
                aria-label={t("m4.connectors.token")}
              />
            </div>
            <p className="text-muted-foreground text-xs">
              {t("m4.connectors.readOnlyNote")}
            </p>
            <div className="grid gap-3 md:grid-cols-2">
              {connectors.map((connector) => (
                <div key={connector.id} className="rounded-lg border p-4">
                  <div className="flex items-center justify-between gap-2">
                    <strong>{connector.name}</strong>
                    <span className="text-muted-foreground text-xs">
                      {connector.configured
                        ? t("m4.connectors.configured")
                        : connector.status === "coming_soon"
                          ? t("m4.connectors.comingSoon")
                          : connector.status}
                    </span>
                  </div>
                  <p className="text-muted-foreground mt-1 text-sm">
                    {connector.description}
                  </p>
                  <Button
                    className="mt-3"
                    size="sm"
                    variant="outline"
                    disabled={
                      connector.status === "coming_soon" ||
                      !connectorCompita.trim() ||
                      !connectorToken.trim()
                    }
                    onClick={() =>
                      void run(async () => {
                        await configureM4Connector(
                          connectorCompita.trim(),
                          connector.id,
                          true,
                          connectorToken.trim(),
                        )
                        setConnectorToken("")
                      })
                    }
                  >
                    {t("m4.connectors.configure")}
                  </Button>
                </div>
              ))}
            </div>
          </div>
        )}

        {tab === "onboarding" && (
          <div className="mx-auto max-w-3xl space-y-4">
            {onboarding && (
              <>
                <section className="rounded-lg border p-4">
                  <h3 className="font-medium">{t("m4.onboarding.free")}</h3>
                  <div className="mt-2 flex flex-wrap gap-2">
                    {onboarding.free_providers.map((provider) => (
                      <span
                        key={provider.id}
                        className="bg-muted rounded-full px-3 py-1 text-xs"
                      >
                        {provider.name}
                      </span>
                    ))}
                  </div>
                </section>
                <section className="rounded-lg border p-4">
                  <h3 className="font-medium">{t("m4.onboarding.local")}</h3>
                  {onboarding.local_providers.length === 0 ? (
                    <p className="text-muted-foreground mt-2 text-sm">
                      {t("m4.onboarding.none")}
                    </p>
                  ) : (
                    <div className="mt-2 flex flex-wrap gap-2">
                      {onboarding.local_providers.map((provider) => (
                        <button
                          key={provider.id}
                          type="button"
                          className="rounded-full border px-3 py-1 text-xs"
                          onClick={() => setVerifyTarget(`${provider.id}:`)}
                        >
                          {provider.name}
                        </button>
                      ))}
                    </div>
                  )}
                </section>
              </>
            )}
            <div className="flex gap-2">
              <Input
                value={verifyTarget}
                onChange={(event) => setVerifyTarget(event.target.value)}
                placeholder={t("m4.onboarding.target")}
                aria-label={t("m4.onboarding.target")}
              />
              <Button
                disabled={!verifyTarget.trim()}
                onClick={async () => {
                  try {
                    const result = await verifyM4Onboarding(verifyTarget.trim())
                    setVerifyResult(
                      result.verified
                        ? t("m4.onboarding.verified")
                        : t("m4.onboarding.notVerified"),
                    )
                  } catch (cause) {
                    setVerifyResult(
                      cause instanceof Error ? cause.message : String(cause),
                    )
                  }
                }}
              >
                {t("m4.onboarding.verify")}
              </Button>
            </div>
            {verifyResult && (
              <p className="text-muted-foreground text-sm">{verifyResult}</p>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
