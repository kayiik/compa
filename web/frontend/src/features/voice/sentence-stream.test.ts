import { describe, expect, it } from "vitest"

import { SentenceStream } from "./sentence-stream"

describe("streamed sentences", () => {
  it("speaks complete sentences immediately and a final fragment once", () => {
    const stream = new SentenceStream()
    expect(stream.update("First sen").sentences).toEqual([])
    expect(stream.update("First sentence. Sec").sentences).toEqual([
      "First sentence.",
    ])
    expect(stream.update("First sentence. Second!").sentences).toEqual([
      "Second!",
    ])
    expect(
      stream.update("First sentence. Second! Last fragment", true).sentences,
    ).toEqual(["Last fragment"])
    expect(
      stream.update("First sentence. Second! Last fragment", true).sentences,
    ).toEqual([])
  })

  it("keeps abbreviations, initials and decimals intact", () => {
    const stream = new SentenceStream()
    expect(
      stream.update("Dr. Smith met J. Brown in the U.S. at 3.").sentences,
    ).toEqual([])
    expect(
      stream.update("Dr. Smith met J. Brown in the U.S. at 3.14 pm. Next")
        .sentences,
    ).toEqual(["Dr. Smith met J. Brown in the U.S. at 3.14 pm."])
  })

  it("strips markdown, code and artifacts without speaking partial code blocks", () => {
    const stream = new SentenceStream()
    expect(
      stream.update("**Hello**.\n```js\nconsole.log('secret.');").sentences,
    ).toEqual(["Hello."])
    expect(
      stream.update(
        '**Hello**.\n```js\nconsole.log(\'secret.\');\n```\n@artifact {"url":"https://file.example/a"}\nRead [the docs](https://docs.example/a).\n',
      ).sentences,
    ).toEqual(["Read the docs."])
  })

  it("handles punctuation without spaces and revision of already-spoken text", () => {
    const stream = new SentenceStream()
    expect(stream.update("你好。下一句！").sentences).toEqual([
      "你好。",
      "下一句！",
    ])
    expect(stream.update("Corrected answer.")).toEqual({
      sentences: ["Corrected answer."],
      revised: true,
    })
    stream.reset()
    expect(stream.update("Another conversation.").revised).toBe(false)
  })
})
