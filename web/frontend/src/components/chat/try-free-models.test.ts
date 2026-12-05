import type { TFunction } from "i18next"
import { toast } from "sonner"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { autoConnectFreeProviders } from "@/api/provider-instances"
import { saveFreeTest } from "@/components/models/provider-model"
import i18n from "@/i18n"

import { tryFreeModels } from "./try-free-models"

vi.mock("sonner", () => ({
  toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn() },
}))
vi.mock("@/api/provider-instances", () => ({
  autoConnectFreeProviders: vi.fn(),
}))
vi.mock("@/components/models/provider-model", () => ({
  saveFreeTest: vi.fn(),
}))

const t = i18n.t.bind(i18n) as TFunction
const reply = (verified: number) => ({
  ok: true,
  total: 2,
  catalog_discovered: 2,
  verified,
  instances: [],
  outcomes: [],
})

beforeEach(() => {
  vi.mocked(toast.success).mockClear()
  vi.mocked(toast.warning).mockClear()
  vi.mocked(toast.error).mockClear()
  vi.mocked(saveFreeTest).mockClear()
})

describe("tryFreeModels", () => {
  it("adds the free models that answer and reports them", async () => {
    vi.mocked(autoConnectFreeProviders).mockResolvedValue(reply(2))
    await expect(tryFreeModels(t)).resolves.toBe(true)
    expect(saveFreeTest).toHaveBeenCalledWith(
      expect.objectContaining({ verified: 2, outcomes: [] }),
    )
    expect(toast.success).toHaveBeenCalledWith("Added 2 free models to Chat.")
  })

  it("says so when no free model answers", async () => {
    vi.mocked(autoConnectFreeProviders).mockResolvedValue(reply(0))
    await expect(tryFreeModels(t)).resolves.toBe(false)
    expect(toast.warning).toHaveBeenCalledWith(
      "None of the free models answered. Open Models to see why, or connect a provider there.",
    )
    expect(toast.success).not.toHaveBeenCalled()
  })

  it("reports a request that failed", async () => {
    vi.mocked(autoConnectFreeProviders).mockRejectedValue(new Error("offline"))
    await expect(tryFreeModels(t)).resolves.toBe(false)
    expect(toast.error).toHaveBeenCalledWith("The free provider test failed.")
  })
})
