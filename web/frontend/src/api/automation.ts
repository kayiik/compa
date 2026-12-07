import { HttpError, launcherFetch } from "@/api/http"

const AUTOMATION_TOKENS_PATH = "/api/agent/automation/tokens"

export interface AutomationToken {
  id: string
  name: string
  created_at: string
  last_used_at?: string
}

export interface CreatedAutomationToken {
  token: string
  details: AutomationToken
}

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const res = await launcherFetch(path, options)
  if (!res.ok) {
    const body = (await res.json().catch(() => null)) as {
      error?: string
    } | null
    throw new HttpError(
      body?.error || `API error: ${res.status} ${res.statusText}`,
      res.status,
    )
  }
  return res.json() as Promise<T>
}

export function getAutomationTokens(): Promise<{ tokens: AutomationToken[] }> {
  return request(AUTOMATION_TOKENS_PATH)
}

export function createAutomationToken(
  name: string,
): Promise<CreatedAutomationToken> {
  return request(AUTOMATION_TOKENS_PATH, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name }),
  })
}

export function revokeAutomationToken(id: string): Promise<{ ok: boolean }> {
  return request(`${AUTOMATION_TOKENS_PATH}/${encodeURIComponent(id)}`, {
    method: "DELETE",
  })
}
