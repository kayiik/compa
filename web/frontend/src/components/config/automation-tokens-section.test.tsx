import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import "@/i18n"

import { AutomationTokensSection } from "./automation-tokens-section"

function renderSection() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <AutomationTokensSection />
    </QueryClientProvider>,
  )
}

describe("AutomationTokensSection", () => {
  afterEach(() => vi.unstubAllGlobals())

  it("lists token metadata without showing a raw token", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({
            tokens: [
              {
                id: "at_123",
                name: "nightly report",
                created_at: "2026-10-18T12:00:00Z",
              },
            ],
          }),
        ),
      ),
    )

    renderSection()

    expect(await screen.findByText("nightly report")).toBeInTheDocument()
    expect(screen.queryByText("compa_at_secret")).not.toBeInTheDocument()
  })

  it("shows a newly created raw token once and refreshes the list", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ tokens: [] })))
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            token: "compa_at_secret",
            details: {
              id: "at_123",
              name: "nightly report",
              created_at: "2026-10-18T12:00:00Z",
            },
          }),
          { status: 201 },
        ),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            tokens: [
              {
                id: "at_123",
                name: "nightly report",
                created_at: "2026-10-18T12:00:00Z",
              },
            ],
          }),
        ),
      )
    vi.stubGlobal("fetch", fetchMock)

    renderSection()
    const name = await screen.findByLabelText("Token name")
    fireEvent.change(name, { target: { value: "nightly report" } })
    fireEvent.click(screen.getByRole("button", { name: "Create token" }))

    expect(
      await screen.findByDisplayValue("compa_at_secret"),
    ).toBeInTheDocument()
    await waitFor(() =>
      expect(screen.getByText("nightly report")).toBeInTheDocument(),
    )
    expect(fetchMock.mock.calls).toEqual([
      [
        "/api/agent/automation/tokens",
        expect.objectContaining({ credentials: "same-origin" }),
      ],
      [
        "/api/agent/automation/tokens",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({ name: "nightly report" }),
        }),
      ],
      [
        "/api/agent/automation/tokens",
        expect.objectContaining({ credentials: "same-origin" }),
      ],
    ])
  })
})
