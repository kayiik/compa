import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { useState } from "react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { validCallConfig } from "@/features/call/settings"
import {
  type CallConfig,
  DEFAULT_CALL_CONFIG,
} from "@/features/voice/voice-client"
import "@/i18n"

import { CallSettings } from "./call-settings"

const probe = vi.hoisted(() => vi.fn().mockResolvedValue(undefined))
vi.mock("@/features/voice/voice-client", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/features/voice/voice-client")>()),
  testCallConnection: probe,
}))
vi.mock("@/api/provider-instances", () => ({
  listProviderInstances: vi.fn().mockResolvedValue({
    instances: [
      {
        id: "google",
        provider_kind: "google",
        state: "enabled",
        display_name: "My Gemini",
      },
      { id: "off", provider_kind: "openai", state: "disabled" },
    ],
  }),
  listProviderTargets: vi.fn().mockResolvedValue({ targets: [] }),
}))

function Form({ save }: { save: () => Promise<boolean> }) {
  const [value, setValue] = useState<CallConfig>({
    ...DEFAULT_CALL_CONFIG,
    target: "google/gemini-2.5-flash-native-audio-latest",
    voice: "Puck",
  })
  return (
    <CallSettings
      value={value}
      onChange={setValue}
      onSave={save}
      disabled={false}
    />
  )
}

describe("call settings", () => {
  afterEach(() => vi.clearAllMocks())
  it("uses provider instances and explicit model IDs without requiring catalog realtime surfaces", async () => {
    render(<Form save={vi.fn().mockResolvedValue(true)} />)
    await waitFor(() =>
      expect(
        screen.getByRole("combobox", { name: "Call provider" }),
      ).toHaveTextContent("My Gemini"),
    )
    expect(screen.getByLabelText("Call model ID")).toHaveValue(
      "gemini-2.5-flash-native-audio-latest",
    )
    expect(screen.getByLabelText("Call voice")).toHaveValue("Puck")
    fireEvent.change(screen.getByLabelText("Call model ID"), {
      target: { value: "gemini-3.8-live" },
    })
    expect(screen.getByLabelText("Call model ID")).toHaveValue(
      "gemini-3.8-live",
    )
  })
  it("saves before a bounded connection test and does not test a refused save", async () => {
    const save = vi.fn().mockResolvedValue(false)
    render(<Form save={save} />)
    fireEvent.click(screen.getByRole("button", { name: "Test connection" }))
    await waitFor(() => expect(save).toHaveBeenCalledOnce())
    expect(probe).not.toHaveBeenCalled()
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "Test connection" }),
      ).toBeEnabled(),
    )
    save.mockResolvedValue(true)
    fireEvent.click(screen.getByRole("button", { name: "Test connection" }))
    await waitFor(() => expect(probe).toHaveBeenCalledOnce())
  })
  it("rejects malformed targets and nonpositive limits before a test", () => {
    expect(validCallConfig({ ...DEFAULT_CALL_CONFIG, target: "google/" })).toBe(
      false,
    )
    expect(validCallConfig({ ...DEFAULT_CALL_CONFIG, max_minutes: 0 })).toBe(
      false,
    )
    expect(validCallConfig({ ...DEFAULT_CALL_CONFIG, language: "en us" })).toBe(
      false,
    )
    expect(
      validCallConfig({
        ...DEFAULT_CALL_CONFIG,
        target: "google/models/gemini-3.8-live",
      }),
    ).toBe(true)
  })
})
