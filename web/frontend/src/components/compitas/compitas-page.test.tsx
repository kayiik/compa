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
  addCompita,
  addCompute,
  getApprovals,
  getComputeState,
  removeCompita,
  removeCompute,
} from "@/api/compute"
import "@/i18n"

import { CompitaDock } from "./compita-dock"
import { CompitasPage } from "./compitas-page"
import { publishComputeState } from "./compute-state"

vi.mock("@/api/compute", () => ({
  addCompita: vi.fn(),
  addCompute: vi.fn(),
  getApprovals: vi.fn(),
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
  publishComputeState(state)
  vi.mocked(getComputeState).mockReset().mockResolvedValue(state)
  vi.mocked(getApprovals).mockReset().mockResolvedValue([])
  vi.mocked(addCompita).mockReset()
  vi.mocked(addCompute).mockReset()
  vi.mocked(removeCompita)
    .mockReset()
    .mockResolvedValue({ ...state, compitas: [] })
  vi.mocked(removeCompute).mockReset().mockResolvedValue(state)
})

describe("CompitasPage M0-4 fixes", () => {
  it("uses dial-in copy instead of the dial-out 0-minute copy", async () => {
    vi.mocked(addCompute).mockResolvedValue({
      compute: {
        id: "dial",
        name: "Dial-in host",
        kind: "remote",
        mode: "dial_in",
        status: "enrolled",
        capabilities: { docker: false },
        isolations: ["machine"],
        compita_count: 0,
        online: true,
      },
      token: "",
      enroll_command: "compa-kernel compute serve",
      expires_in_minutes: 0,
    })
    render(<CompitasPage />)
    await screen.findByRole("button", { name: "Re-detect Docker" })
    fireEvent.change(
      screen.getByDisplayValue(
        "Dial out (the machine connects to Compa, recommended)",
      ),
      { target: { value: "dial_in" } },
    )
    fireEvent.change(screen.getByPlaceholderText("Compute name"), {
      target: { value: "Dial-in host" },
    })
    fireEvent.change(screen.getByPlaceholderText("https://host:port"), {
      target: { value: "https://compute.example" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Add compute" }))
    expect(
      await screen.findByText(
        "Run this on the other machine and keep it running. Compa connects to it at the address you gave. Use HTTPS or a private network.",
      ),
    ).toBeInTheDocument()
  })

  it("keeps add-Compita drafts on submit failure", async () => {
    vi.mocked(addCompita).mockRejectedValue(new Error("submit failed"))
    render(<CompitasPage />)
    await screen.findByRole("button", { name: "Re-detect Docker" })
    fireEvent.change(screen.getByPlaceholderText("Compita name"), {
      target: { value: "Draft helper" },
    })
    fireEvent.change(screen.getByPlaceholderText("What it is for"), {
      target: { value: "Draft description" },
    })
    fireEvent.change(screen.getByDisplayValue("Choose compute"), {
      target: { value: "local" },
    })
    fireEvent.change(screen.getByDisplayValue("Choose isolation"), {
      target: { value: "machine" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Create Compita" }))
    await screen.findByText("submit failed")
    expect(screen.getByPlaceholderText("Compita name")).toHaveValue(
      "Draft helper",
    )
    expect(screen.getByPlaceholderText("What it is for")).toHaveValue(
      "Draft description",
    )
  })

  it("shows the cached first Compita in the dock immediately", async () => {
    render(<CompitaDock />)
    fireEvent.click(await screen.findByRole("button", { name: "Compitas" }))
    expect(
      await screen.findByRole("button", { name: "Researcher" }),
    ).toBeInTheDocument()
  })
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
