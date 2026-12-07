import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import {
  configureM4Connector,
  getM4Connectors,
  getM4Onboarding,
  getM4Playbooks,
  getM4Rooms,
  getM4Templates,
} from "@/api/m4"
import { SidebarProvider } from "@/components/ui/sidebar"
import "@/i18n"

import { M4SuperpowersPage } from "./m4-superpowers-page"

vi.mock("@/api/m4", () => ({
  getM4Rooms: vi.fn(),
  createM4Room: vi.fn(),
  archiveM4Room: vi.fn(),
  restoreM4Room: vi.fn(),
  getM4Playbooks: vi.fn(),
  createM4Playbook: vi.fn(),
  runM4Playbook: vi.fn(),
  getM4Templates: vi.fn(),
  installM4Template: vi.fn(),
  saveM4Chat: vi.fn(),
  getM4Routines: vi.fn(),
  setM4RoutineEnabled: vi.fn(),
  getM4Connectors: vi.fn(),
  configureM4Connector: vi.fn(),
  getM4Onboarding: vi.fn(),
  verifyM4Onboarding: vi.fn(),
}))

beforeEach(() => {
  vi.mocked(getM4Rooms).mockResolvedValue({ rooms: [] })
  vi.mocked(getM4Playbooks).mockResolvedValue({ playbooks: [] })
  vi.mocked(getM4Templates).mockResolvedValue({
    templates: [
      {
        id: "morning-brief",
        name: "Morning Brief",
        description: "Daily summary",
        markdown: "# Brief",
      },
      {
        id: "pr-triage",
        name: "PR Triage",
        description: "Review pull requests",
        markdown: "# Triage",
      },
    ],
  })
  vi.mocked(getM4Connectors).mockResolvedValue({
    connectors: [
      {
        id: "github",
        name: "GitHub",
        description: "Read PRs",
        read_only: true,
        status: "available",
        configured: false,
      },
    ],
  })
  vi.mocked(getM4Onboarding).mockResolvedValue({
    free_providers: [
      { id: "pollinations", name: "Pollinations", status: "available" },
    ],
    local_providers: [
      { id: "ollama", name: "Ollama", endpoint: "http://127.0.0.1:11434" },
    ],
    extension_plan: "optional",
  })
})

describe("M4 superpowers", () => {
  it("shows Rooms, Templates, Playbooks, Connectors and Onboarding tabs", () => {
    render(
      <SidebarProvider>
        <M4SuperpowersPage />
      </SidebarProvider>,
    )

    for (const name of [
      "Rooms",
      "Templates",
      "Playbooks",
      "Connectors",
      "Onboarding",
    ]) {
      expect(screen.getByRole("tab", { name })).toBeInTheDocument()
    }
  })

  it("opens templates and shows starter Compita cards", async () => {
    render(
      <SidebarProvider>
        <M4SuperpowersPage />
      </SidebarProvider>,
    )
    fireEvent.click(screen.getByRole("tab", { name: "Templates" }))
    expect(await screen.findByText("Morning Brief")).toBeInTheDocument()
    expect(screen.getByText("PR Triage")).toBeInTheDocument()
  })

  it("requires a Compita and token before configuring a connector", async () => {
    render(
      <SidebarProvider>
        <M4SuperpowersPage />
      </SidebarProvider>,
    )
    fireEvent.click(screen.getByRole("tab", { name: "Connectors" }))
    const configure = await screen.findByRole("button", { name: "Configure" })
    expect(configure).toBeDisabled()
    fireEvent.change(screen.getByLabelText("Compita ID"), {
      target: { value: "ana" },
    })
    fireEvent.change(screen.getByLabelText(/Access token/), {
      target: { value: "ghp_x" },
    })
    expect(configure).toBeEnabled()
    fireEvent.click(configure)
    await waitFor(() =>
      expect(configureM4Connector).toHaveBeenCalledWith(
        "ana",
        "github",
        true,
        "ghp_x",
      ),
    )
  })

  it("shows local onboarding choices", async () => {
    render(
      <SidebarProvider>
        <M4SuperpowersPage />
      </SidebarProvider>,
    )
    fireEvent.click(screen.getByRole("tab", { name: "Onboarding" }))
    expect(await screen.findByText("Ollama")).toBeInTheDocument()
    expect(screen.getByText("Pollinations")).toBeInTheDocument()
  })
})
