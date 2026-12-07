import type { TFunction } from "i18next"
import { toast } from "sonner"

import { autoConnectFreeProviders } from "@/api/provider-instances"
import { saveFreeTest } from "@/components/models/provider-model"

export async function tryFreeModels(t: TFunction): Promise<boolean> {
  try {
    const res = await autoConnectFreeProviders()
    saveFreeTest({
      at: new Date().toISOString(),
      verified: res.verified,
      outcomes: res.outcomes ?? [],
    })
    if (res.verified > 0) {
      toast.success(t("models.freeTest.toastAdded", { count: res.verified }))
      return true
    }
    toast.warning(t("chat.empty.freeNone"))
    return false
  } catch {
    toast.error(t("models.freeTest.failed"))
    return false
  }
}
