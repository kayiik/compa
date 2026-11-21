import { IconLoader2, IconPhoneCall } from "@tabler/icons-react"
import { useEffect, useId, useRef, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"

import {
  type ProviderInstance,
  type ProviderTarget,
  listProviderInstances,
  listProviderTargets,
} from "@/api/provider-instances"
import { instanceDisplayName } from "@/components/models/provider-model"
import { AdvancedSection, Field } from "@/components/shared-form"
import { Button } from "@/components/ui/button"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { validCallConfig } from "@/features/call/settings"
import {
  type CallConfig,
  DEFAULT_CALL_CONFIG,
  testCallConnection,
} from "@/features/voice/voice-client"

interface Props {
  value?: CallConfig
  onChange: (value: CallConfig) => void
  onSave: () => Promise<boolean>
  disabled: boolean
}

export function CallSettings({ value, onChange, onSave, disabled }: Props) {
  const { t } = useTranslation()
  const id = useId()
  const settings = { ...DEFAULT_CALL_CONFIG, ...value }
  const slash = settings.target.indexOf("/")
  const provider = slash < 0 ? "" : settings.target.slice(0, slash)
  const model = slash < 0 ? "" : settings.target.slice(slash + 1)
  const [instances, setInstances] = useState<ProviderInstance[]>([])
  const [targets, setTargets] = useState<ProviderTarget[]>([])
  const [testing, setTesting] = useState(false)
  const pending = useRef<AbortController | null>(null)
  useEffect(() => {
    let active = true
    void Promise.all([listProviderInstances(), listProviderTargets(true)])
      .then(([list, catalog]) => {
        if (active) {
          setInstances(list.instances ?? [])
          setTargets(catalog.targets ?? [])
        }
      })
      .catch(() => {})
    return () => {
      active = false
      pending.current?.abort()
    }
  }, [])
  const offered = instances.filter(
    (instance) =>
      instance.state === "enabled" &&
      (["google", "gemini", "openai"].includes(instance.provider_kind) ||
        settings.protocol !== "" ||
        instance.id === provider),
  )
  const update = (patch: Partial<CallConfig>) =>
    onChange({ ...settings, ...patch })
  const test = async () => {
    if (!validCallConfig(settings)) {
      toast.error(t("call.settings.invalid"))
      return
    }
    setTesting(true)
    const controller = new AbortController()
    pending.current = controller
    try {
      if (!(await onSave()) || controller.signal.aborted) return
      await testCallConnection(controller.signal)
      if (!controller.signal.aborted)
        toast.success(t("call.settings.testPassed"))
    } catch (cause) {
      if (!controller.signal.aborted)
        toast.error(
          cause instanceof Error
            ? cause.message
            : t("call.settings.testFailed"),
        )
    } finally {
      if (!controller.signal.aborted) setTesting(false)
      if (pending.current === controller) pending.current = null
    }
  }
  return (
    <Card size="sm">
      <CardHeader className="border-border border-b">
        <CardTitle>{t("call.settings.title")}</CardTitle>
        <CardDescription>{t("call.settings.description")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4 pt-4">
        <Field label={t("call.settings.provider")}>
          <Select
            value={provider || "__off__"}
            onValueChange={(instance) =>
              update({
                target: instance === "__off__" ? "" : `${instance}/${model}`,
              })
            }
            disabled={disabled || testing}
          >
            <SelectTrigger
              aria-label={t("call.settings.provider")}
              className="h-9"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__off__">{t("call.settings.none")}</SelectItem>
              {provider && !offered.some((item) => item.id === provider) && (
                <SelectItem value={provider} disabled>
                  {provider}
                </SelectItem>
              )}
              {offered.map((instance) => (
                <SelectItem key={instance.id} value={instance.id}>
                  {instanceDisplayName(instance)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        {offered.length === 0 && (
          <p className="text-muted-foreground text-sm">
            {t("call.settings.connect")}
          </p>
        )}
        <Field
          label={t("call.settings.model")}
          hint={t("call.settings.modelHint")}
          htmlFor={`${id}-model`}
        >
          <Input
            id={`${id}-model`}
            list={`${id}-models`}
            value={model}
            disabled={!provider || disabled || testing}
            spellCheck={false}
            placeholder={
              instances.find((item) => item.id === provider)?.provider_kind ===
              "openai"
                ? "gpt-live-1"
                : "gemini-2.5-flash-native-audio-latest"
            }
            onChange={(event) =>
              update({ target: `${provider}/${event.target.value}` })
            }
          />
          <datalist id={`${id}-models`}>
            {targets
              .filter(
                (target) =>
                  target.instance_id === provider &&
                  /live|native-audio/.test(target.model_id),
              )
              .map((target) => (
                <option key={target.target} value={target.model_id}>
                  {target.label || target.model_id}
                </option>
              ))}
          </datalist>
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field
            label={t("call.settings.voice")}
            hint={t("call.settings.voiceHint")}
            htmlFor={`${id}-voice`}
          >
            <Input
              id={`${id}-voice`}
              value={settings.voice}
              placeholder="Puck"
              disabled={disabled || testing}
              spellCheck={false}
              onChange={(event) => update({ voice: event.target.value })}
            />
          </Field>
          <Field
            label={t("call.settings.language")}
            hint={t("call.settings.languageHint")}
            htmlFor={`${id}-language`}
          >
            <Input
              id={`${id}-language`}
              value={settings.language}
              placeholder="en"
              disabled={disabled || testing}
              spellCheck={false}
              onChange={(event) => update({ language: event.target.value })}
            />
          </Field>
        </div>
        <AdvancedSection label={t("call.settings.limits")}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("call.settings.maximum")} htmlFor={`${id}-maximum`}>
              <Input
                id={`${id}-maximum`}
                type="number"
                min={1}
                step={1}
                value={settings.max_minutes || ""}
                disabled={disabled || testing}
                onChange={(event) =>
                  update({
                    max_minutes:
                      event.target.value === ""
                        ? 0
                        : event.target.valueAsNumber,
                  })
                }
              />
            </Field>
            <Field label={t("call.settings.idle")} htmlFor={`${id}-idle`}>
              <Input
                id={`${id}-idle`}
                type="number"
                min={1}
                step={1}
                value={settings.idle_seconds || ""}
                disabled={disabled || testing}
                onChange={(event) =>
                  update({
                    idle_seconds:
                      event.target.value === ""
                        ? 0
                        : event.target.valueAsNumber,
                  })
                }
              />
            </Field>
          </div>
          <Field label={t("call.settings.fallback")}>
            <Select
              value={settings.fallback}
              onValueChange={(fallback) =>
                update({ fallback: fallback as CallConfig["fallback"] })
              }
              disabled={disabled || testing}
            >
              <SelectTrigger aria-label={t("call.settings.fallback")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="hands_free">
                  {t("call.settings.handsFree")}
                </SelectItem>
                <SelectItem value="none">
                  {t("call.settings.noFallback")}
                </SelectItem>
              </SelectContent>
            </Select>
          </Field>
          <Field label={t("call.settings.protocol")}>
            <Select
              value={settings.protocol || "__auto__"}
              onValueChange={(protocol) =>
                update({
                  protocol:
                    protocol === "__auto__"
                      ? ""
                      : (protocol as CallConfig["protocol"]),
                })
              }
              disabled={disabled || testing}
            >
              <SelectTrigger aria-label={t("call.settings.protocol")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__auto__">
                  {t("call.settings.automatic")}
                </SelectItem>
                <SelectItem value="gemini-live">Gemini Live</SelectItem>
                <SelectItem value="gpt-live">GPT-Live</SelectItem>
              </SelectContent>
            </Select>
          </Field>
        </AdvancedSection>
        <div className="flex flex-wrap items-center gap-3">
          <Button
            type="button"
            variant="outline"
            disabled={
              disabled ||
              testing ||
              !settings.target ||
              !validCallConfig(settings)
            }
            onClick={() => void test()}
          >
            {testing ? (
              <IconLoader2 className="size-4 animate-spin" />
            ) : (
              <IconPhoneCall className="size-4" />
            )}
            {t(testing ? "call.settings.testing" : "call.settings.test")}
          </Button>
          <p className="text-muted-foreground max-w-prose text-xs">
            {t("call.settings.testHint")}
          </p>
        </div>
      </CardContent>
    </Card>
  )
}
