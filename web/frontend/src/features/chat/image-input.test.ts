import type { TFunction } from "i18next"
import { describe, expect, it, vi } from "vitest"

import { buildChatAttachments } from "./image-input"

vi.mock("sonner", () => ({ toast: { error: vi.fn() } }))

const t = ((key: string) => key) as unknown as TFunction

describe("buildChatAttachments", () => {
  it("gives files without a browser MIME type a server-accepted data URL", async () => {
    const [attachment] = await buildChatAttachments(
      [new File(["# notes"], "notes.md")],
      t,
    )
    expect(attachment.type).toBe("file")
    expect(attachment.url).toMatch(/^data:text\/markdown;base64,/)
  })

  it("rejects media the server would refuse", async () => {
    const attachments = await buildChatAttachments(
      [
        new File(["x"], "clip.webm", { type: "video/webm" }),
        new File(["x"], "logo.svg", { type: "image/svg+xml" }),
      ],
      t,
    )
    expect(attachments).toEqual([])
  })
})
