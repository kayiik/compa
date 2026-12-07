import { describe, expect, it } from "vitest"

import { buildChatMessagePayload } from "./controller"

describe("buildChatMessagePayload", () => {
  it("omits selection when it is absent", () => {
    expect(buildChatMessagePayload({ content: " hello " })).toEqual({
      content: "hello",
      media: [],
    })
  })

  it("sends exact selection for normal and context messages", () => {
    expect(
      buildChatMessagePayload({ content: "hello", selection: " first/model " }),
    ).toMatchObject({ selection: "first/model" })
    expect(
      buildChatMessagePayload({ content: "/context", selection: "primary" }),
    ).toEqual({ content: "/context", media: [], selection: "primary" })
  })

  it("sends each attachment once and flags temporary turns", () => {
    const payload = buildChatMessagePayload({
      content: "see file",
      temporary: true,
      attachments: [
        {
          type: "file",
          filename: "a.pdf",
          url: "data:application/pdf;base64,QQ==",
        },
      ],
    })
    expect(payload.media).toEqual(["data:application/pdf;base64,QQ=="])
    expect(payload).not.toHaveProperty("attachments")
    expect(payload.temporary).toBe(true)
  })

  it("sends the recording independently from images and its untrusted duration", () => {
    expect(
      buildChatMessagePayload({
        content: "",
        voice: { dataUrl: "data:audio/wav;base64,recording", durationMs: 1000 },
      }),
    ).toEqual({
      content: "",
      media: [],
      voice: "data:audio/wav;base64,recording",
    })
  })
})
