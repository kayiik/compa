import assert from "node:assert/strict"
import { createServer } from "node:http"

import test from "node:test"

import { attachFakeGemini } from "./fake-gemini.mjs"

test(
  "Gemini UAT fixture delegates work, answers a question and confirms a normal close",
  { timeout: 5000 },
  async () => {
    const server = createServer()
    const observed = {}
    const closeClients = attachFakeGemini(server, observed)
    await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve))
    const socket = new WebSocket(
      `ws://127.0.0.1:${server.address().port}/ws/google.ai.generativelanguage.v1alpha.GenerativeService.BidiGenerateContent`,
    )
    const messages = []
    let wake = () => {}
    socket.addEventListener("message", (event) => {
      messages.push(JSON.parse(event.data))
      wake()
    })
    const next = async (predicate) => {
      for (;;) {
        const index = messages.findIndex(predicate)
        if (index >= 0) return messages.splice(index, 1)[0]
        await new Promise((resolve) => {
          wake = resolve
        })
      }
    }
    try {
      await new Promise((resolve, reject) => {
        socket.addEventListener("open", resolve, { once: true })
        socket.addEventListener("error", reject, { once: true })
      })
      socket.send(JSON.stringify({ setup: { model: "models/fixture" } }))
      await next((message) => message.setupComplete)
      const first = await next((message) => message.toolCall)
      assert.equal(
        first.toolCall.functionCalls[0].args.request,
        "UAT_CALL_WRITE",
      )
      const update = (id, content) =>
        socket.send(
          JSON.stringify({
            toolResponse: {
              functionResponses: [
                {
                  id,
                  name: "delegate",
                  response: { content },
                  willContinue: true,
                  scheduling: "WHEN_IDLE",
                },
              ],
            },
          }),
        )
      update("uat-call-write", "Result: UAT_CALL_WRITE_COMPLETE")
      assert.equal(
        (await next((message) => message.toolCall)).toolCall.functionCalls[0]
          .args.request,
        "UAT_CALL_ASK",
      )
      update("uat-call-ask", "Question: Which color? 1. Red 2. Blue")
      assert.equal(
        (await next((message) => message.toolCall)).toolCall.functionCalls[0]
          .args.request,
        "Blue",
      )
      update("uat-call-answer", "Result: UAT_CALL_ASK_COMPLETE")
      assert.equal(
        (await next((message) => message.toolCall)).toolCall.functionCalls[0]
          .args.request,
        "UAT_CALL_STOP",
      )
      update("uat-call-stop", "Result: Stopped.")
      await next(
        (message) =>
          message.serverContent?.outputTranscription?.text ===
          "Result: Stopped.",
      )
      const closed = new Promise((resolve) =>
        socket.addEventListener("close", resolve, { once: true }),
      )
      socket.close(1000)
      assert.equal((await closed).code, 1000)
      assert.equal(observed.call.spokenAnswers, 1)
      assert.equal(observed.call.stopped, 1)
    } finally {
      socket.close()
      closeClients()
      await new Promise((resolve) => server.close(resolve))
    }
  },
)
