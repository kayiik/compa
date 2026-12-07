import type { TFunction } from "i18next"
import { toast } from "sonner"

import { restartGateway } from "@/api/gateway"
import { refreshGatewayState, updateGatewayStore } from "@/store/gateway"

async function restartFromNotice(t: TFunction) {
  try {
    await restartGateway()
    updateGatewayStore({ status: "restarting", restartRequired: false })
  } catch {
    toast.error(t("header.gateway.restartFailed"))
  } finally {
    await refreshGatewayState({ force: true })
  }
}

export function showRestartRequiredToast(t: TFunction, name: string) {
  toast.warning(t("common.restartRequiredTitle"), {
    description: t("common.restartRequiredDesc", { name }),
    duration: 10_000,
    action: {
      label: t("header.gateway.action.restart"),
      onClick: () => void restartFromNotice(t),
    },
  })
}

export function showSaveSuccessOrRestartToast(
  t: TFunction,
  savedMessage: string,
  name: string,
  restartRequired: boolean,
) {
  if (restartRequired) {
    showRestartRequiredToast(t, name)
    return
  }
  toast.success(savedMessage)
}
