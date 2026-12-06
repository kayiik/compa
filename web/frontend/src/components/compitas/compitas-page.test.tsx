import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import {
  type ComputeState,
  getComputeState,
  removeCompita,
  removeCompute,
} from "@/api/compute"
import "@/i18n"

import { CompitasPage } from "./compitas-page"

vi.mock("@/api/compute", () => ({
  addCompita: vi.fn(),
  addCompute: vi.fn(),
  getComputeState: vi.fn(),
  refreshCompute: vi.fn(),
  refreshLocalCompute: vi.fn(),
  reissueComputeToken: vi.fn(),
  removeCompita: vi.fn(),
  removeCompute: vi.fn(),
  setComputeEnabled: vi.fn(),
}))
vi.mock("@/components/compitas/compita-chat", () => ({
  CompitaChat: () => null,
}))
vi.mock("@/components/ui/sidebar", () => ({
  SidebarTrigger: () => null,
}))

const state: ComputeState = {
  enabled: true,
  computes: [
    {
      id: "local",
      name: "This computer",
      kind: "local",
      status: "enrolled",
      capabilities: { docker: false },
      isolations: ["machine"],
      compita_count: 1,
      online: true,
    },
    {
      id: "box",
      name: "Workshop box",
      kind: "remote",
      mode: "dial_out",
      status: "enrolled",
      capabilities: { docker: true, docker_version: "29.0" },
      isolations: ["machine", "container"],
      compita_count: 0,
      online: true,
    },
  ],
  compitas: [
    {
      id: "res",
      name: "Researcher",
      compute_id: "local",
      isolation: "machine",
    },
  ],
}

// The page lists the other computer's Remove first, then the Compita's.
const removeButtons = () => screen.findAllByRole("button", { name: "Remove" })

beforeEach(() => {
  vi.mocked(getComputeState).mockReset().mockResolvedValue(state)
  vi.mocked(removeCompita)
    .mockReset()
    .mockResolvedValue({ ...state, compitas: [] })
  vi.mocked(removeCompute).mockReset().mockResolvedValue(state)
})

describe("CompitasPage removal", () => {
  it("asks before removing a Compita and says its files stay", async () => {
    render(<CompitasPage />)
    const buttons = await removeButtons()
    expect(buttons).toHaveLength(2)
    fireEvent.click(buttons[1])
    const dialog = await screen.findByRole("alertdialog")
    expect(within(dialog).getByText("Remove Researcher?")).toBeInTheDocument()
    expect(within(dialog).getByText(/stay on disk/)).toBeInTheDocument()
    expect(removeCompita).not.toHaveBeenCalled()
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove" }))
    await waitFor(() => expect(removeCompita).toHaveBeenCalledWith("res"))
  })

  it("keeps the Compita when the question is cancelled", async () => {
    render(<CompitasPage />)
    fireEvent.click((await removeButtons())[1])
    const dialog = await screen.findByRole("alertdialog")
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }))
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull())
    expect(removeCompita).not.toHaveBeenCalled()
  })

  it("asks before removing another computer", async () => {
    render(<CompitasPage />)
    fireEvent.click((await removeButtons())[0])
    const dialog = await screen.findByRole("alertdialog")
    expect(within(dialog).getByText("Remove Workshop box?")).toBeInTheDocument()
    expect(
      within(dialog).getByText(/Nothing on it is deleted/),
    ).toBeInTheDocument()
    expect(removeCompute).not.toHaveBeenCalled()
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove" }))
    await waitFor(() => expect(removeCompute).toHaveBeenCalledWith("box"))
  })
})
