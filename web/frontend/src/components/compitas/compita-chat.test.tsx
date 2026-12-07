import { fireEvent, render, screen } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import {
  getApprovals,
  getCompitaChat,
  getConnections,
  getObjective,
  getTriggers,
} from "@/api/compute"
import "@/i18n"

import { CompitaChat } from "./compita-chat"

vi.mock("@/api/compute", () => ({
  getApprovals: vi.fn(),
  getCompitaChat: vi.fn(),
  getObjective: vi.fn(),
  getTriggers: vi.fn(),
  getConnections: vi.fn(),
  decideApproval: vi.fn(),
  objectiveAction: vi.fn(),
  sendCompitaMessage: vi.fn(),
  startObjective: vi.fn(),
  addSchedule: vi.fn(),
  createTrigger: vi.fn(),
  removeSchedule: vi.fn(),
  removeConnection: vi.fn(),
  revokeTrigger: vi.fn(),
  setConnection: vi.fn(),
  toggleSchedule: vi.fn(),
}))
vi.mock("@/components/compitas/live", () => ({
  useCompitaLive: () => ({ text: "", tools: [] }),
}))
vi.mock("@/components/compitas/live-browser", () => ({
  LiveBrowser: () => <div>Live browser</div>,
}))

beforeEach(() => {
  vi.mocked(getApprovals).mockReset().mockResolvedValue([])
  vi.mocked(getCompitaChat).mockReset().mockResolvedValue([])
  vi.mocked(getObjective).mockReset().mockResolvedValue({
    objective: null,
    running: false,
    awaiting_approval: 0,
  })
  vi.mocked(getTriggers)
    .mockReset()
    .mockResolvedValue({
      schedules: [],
      trigger: { enabled: false, instruction: "", pending: 0 },
    })
  vi.mocked(getConnections).mockReset().mockResolvedValue([])
})

describe("M3 Compita computer panel", () => {
  it("shows the synchronized Chat, Computer, Tasks, Memory, and Setup tabs", async () => {
    render(<CompitaChat id="res" name="Researcher" browser />)

    const tabs = await screen.findByRole("tablist", {
      name: "Compita workspace",
    })
    expect(tabs).toBeInTheDocument()
    for (const name of ["Chat", "Computer", "Tasks", "Memory", "Setup"]) {
      expect(screen.getByRole("tab", { name })).toBeInTheDocument()
    }

    fireEvent.click(screen.getByRole("tab", { name: "Computer" }))
    expect(screen.getByText("Live browser")).toBeInTheDocument()
  })

  it("lets a paused objective be resumed", async () => {
    vi.mocked(getObjective).mockResolvedValue({
      objective: {
        goal: "Ship it",
        status: "paused",
        turns: 1,
        max_turns: 5,
      },
      running: false,
      awaiting_approval: 0,
    } as Awaited<ReturnType<typeof getObjective>>)
    render(<CompitaChat id="res" name="Researcher" />)
    fireEvent.click(screen.getByRole("tab", { name: "Tasks" }))
    expect(
      await screen.findByRole("button", { name: /resume/i }),
    ).toBeInTheDocument()
  })
})
