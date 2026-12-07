import type { TFunction } from "i18next"
import { toast } from "sonner"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { restartGateway } from "@/api/gateway"
import i18n from "@/i18n"
import { refreshGatewayState, updateGatewayStore } from "@/store/gateway"

import {
  showRestartRequiredToast,
  showSaveSuccessOrRestartToast,
} from "./restart-required"

vi.mock("sonner", () => ({
  toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn() },
}))
vi.mock("@/api/gateway", () => ({ restartGateway: vi.fn() }))
vi.mock("@/store/gateway", () => ({
  refreshGatewayState: vi.fn(async () => null),
  updateGatewayStore: vi.fn(),
}))

const t = i18n.t.bind(i18n) as TFunction

interface Notice {
  description?: string
  duration?: number
  action?: { label: string; onClick: () => void }
}

const lastNotice = () =>
  vi.mocked(toast.warning).mock.calls.at(-1)?.[1] as unknown as Notice

beforeEach(() => {
  vi.mocked(toast.success).mockClear()
  vi.mocked(toast.warning).mockClear()
  vi.mocked(toast.error).mockClear()
  vi.mocked(restartGateway).mockReset().mockResolvedValue({ status: "ok" })
  vi.mocked(refreshGatewayState).mockClear()
  vi.mocked(updateGatewayStore).mockClear()
})

describe("restart-required notice", () => {
  it("offers to restart the gateway from the notice", () => {
    showRestartRequiredToast(t, "Tools")
    expect(toast.warning).toHaveBeenCalledWith(
      "Gateway restart required",
      expect.objectContaining({
        description: expect.stringContaining("Tools"),
      }),
    )
    expect(lastNotice().duration).toBe(10_000)
    expect(lastNotice().action?.label).toBe("Restart gateway")
  })

  it("restarts the gateway when the action is pressed", async () => {
    showRestartRequiredToast(t, "Tools")
    lastNotice().action?.onClick()
    await vi.waitFor(() =>
      expect(refreshGatewayState).toHaveBeenCalledWith({ force: true }),
    )
    expect(restartGateway).toHaveBeenCalledTimes(1)
    expect(updateGatewayStore).toHaveBeenCalledWith({
      status: "restarting",
      restartRequired: false,
    })
    expect(toast.error).not.toHaveBeenCalled()
  })

  it("says so when the restart fails and still refreshes the status", async () => {
    vi.mocked(restartGateway).mockRejectedValue(new Error("down"))
    showRestartRequiredToast(t, "Tools")
    lastNotice().action?.onClick()
    await vi.waitFor(() =>
      expect(refreshGatewayState).toHaveBeenCalledWith({ force: true }),
    )
    expect(toast.error).toHaveBeenCalledWith(
      "The gateway did not restart. Try again from the status menu at the top.",
    )
    expect(updateGatewayStore).not.toHaveBeenCalled()
  })

  it("only confirms the save when no restart is needed", () => {
    showSaveSuccessOrRestartToast(t, "Saved", "Tools", false)
    expect(toast.success).toHaveBeenCalledWith("Saved")
    expect(toast.warning).not.toHaveBeenCalled()
  })
})
