import { launcherFetch } from "@/api/http"

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await launcherFetch(path, init)
  const body = await response.json().catch(() => ({}))
  if (!response.ok) {
    throw new Error(
      (body as { error?: string }).error ??
        `request failed: ${response.status}`,
    )
  }
  return body as T
}

const json = (body: unknown): RequestInit => ({
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify(body),
})

export interface M4Room {
  room_id: string
  name: string
  lead_compita_id: string
  status: string
  members: string[]
  created_at: string
  updated_at: string
}

export interface M4PlaybookStep {
  type: "compita" | "reviewer" | "approval" | "artifact"
  compita_id?: string
  prompt?: string
  artifact?: string
}

export interface M4Playbook {
  playbook_id: string
  name: string
  version: number
  steps: M4PlaybookStep[]
  status: string
  created_at: string
  updated_at: string
}

export interface M4Template {
  id: string
  name: string
  description: string
  markdown: string
}

export interface M4Routine {
  routine_id: string
  name: string
  skill_name: string
  skill_version: number
  enabled: boolean
  trigger: string
  created_at: string
  updated_at: string
}

export interface M4Connector {
  id: string
  name: string
  description: string
  read_only: boolean
  status: string
  configured?: boolean
}

export interface M4Onboarding {
  free_providers: Array<{ id: string; name: string; status: string }>
  local_providers: Array<{
    id: string
    name: string
    endpoint: string
  }>
  extension_plan: "optional"
}

export const getM4Rooms = () => request<{ rooms: M4Room[] }>("/api/m4/rooms")

export const createM4Room = (name: string, lead: string, members: string[]) =>
  request<M4Room>("/api/m4/rooms", json({ name, lead, members }))

export const archiveM4Room = (roomId: string) =>
  request<M4Room>(
    `/api/m4/rooms/${encodeURIComponent(roomId)}/archive`,
    json({}),
  )

export const restoreM4Room = (roomId: string) =>
  request<M4Room>(
    `/api/m4/rooms/${encodeURIComponent(roomId)}/restore`,
    json({}),
  )

export const reassignM4Room = (roomId: string, lead: string) =>
  request<M4Room>(
    `/api/m4/rooms/${encodeURIComponent(roomId)}/reassign`,
    json({ lead }),
  )

export const handoffM4Room = (
  roomId: string,
  from: string,
  to: string,
  artifact: string,
  revision: number,
) =>
  request<{ handoff_id: string }>(
    `/api/m4/rooms/${encodeURIComponent(roomId)}/handoff`,
    json({ from, to, artifact, revision }),
  )

export const getM4Playbooks = () =>
  request<{ playbooks: M4Playbook[] }>("/api/m4/playbooks")

export const createM4Playbook = (name: string, steps: M4PlaybookStep[]) =>
  request<M4Playbook>("/api/m4/playbooks", json({ name, steps }))

export const runM4Playbook = (
  playbookId: string,
  trigger = "manual",
  owner = "owner",
) =>
  request<{ run_id: string; status: string }>(
    `/api/m4/playbooks/${encodeURIComponent(playbookId)}/run`,
    json({ trigger, owner }),
  )

export const getM4Templates = () =>
  request<{ templates: M4Template[] }>("/api/m4/templates")

export const installM4Template = (templateId: string) =>
  request<{ skill: string; name: string; version: number }>(
    `/api/m4/templates/${encodeURIComponent(templateId)}/install`,
    json({}),
  )

export const saveM4Chat = (
  name: string,
  chat: string,
  routine: boolean,
  trigger = "manual",
) =>
  request<{ skill: string; name: string; version: number; routine?: unknown }>(
    "/api/m4/save-chat",
    json({ name, chat, routine, trigger }),
  )

export const getM4Routines = () =>
  request<{ routines: M4Routine[] }>("/api/m4/routines")

export const setM4RoutineEnabled = (routineId: string, enabled: boolean) =>
  request<M4Routine>(
    `/api/m4/routines/${encodeURIComponent(routineId)}/enabled`,
    json({ enabled }),
  )

export const getM4Connectors = (compitaId = "") =>
  request<{ connectors: M4Connector[] }>(
    `/api/m4/connectors${compitaId ? `?compita=${encodeURIComponent(compitaId)}` : ""}`,
  )

export const configureM4Connector = (
  compitaId: string,
  kind: string,
  readOnly: boolean,
  token: string,
) =>
  request<{ connector_id: string }>(
    `/api/compitas/${encodeURIComponent(compitaId)}/connectors/${encodeURIComponent(kind)}`,
    json({ read_only: readOnly, token }),
  )

export const getM4Onboarding = () => request<M4Onboarding>("/api/m4/onboarding")

export const verifyM4Onboarding = (target: string) =>
  request<{ verified: boolean; target: string; reply: string }>(
    "/api/m4/onboarding/verify",
    json({ target }),
  )
