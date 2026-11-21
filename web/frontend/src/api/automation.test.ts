import { afterEach, describe, expect, it, vi } from "vitest"

import {
  createAutomationToken,
  getAutomationTokens,
  revokeAutomationToken,
} from "./automation"

describe("automation API", () => {
  afterEach(() => vi.unstubAllGlobals())

  it("lists, creates, and revokes launcher-owned tokens", async () => {
    const fetchMock = vi
      .fn()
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
      .mockResolvedValueOnce(new Response(JSON.stringify({ ok: true })))
    vi.stubGlobal("fetch", fetchMock)

    await expect(getAutomationTokens()).resolves.toMatchObject({
      tokens: [{ id: "at_123", name: "nightly report" }],
    })
    await expect(
      createAutomationToken("nightly report"),
    ).resolves.toMatchObject({
      token: "compa_at_secret",
    })
    await expect(revokeAutomationToken("at_123")).resolves.toEqual({ ok: true })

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
        "/api/agent/automation/tokens/at_123",
        expect.objectContaining({ method: "DELETE" }),
      ],
    ])
  })

  it("uses the API's safe error text", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({ error: "automation: token name is required" }),
          {
            status: 400,
          },
        ),
      ),
    )
    await expect(createAutomationToken("")).rejects.toThrow(
      "automation: token name is required",
    )
  })
})
