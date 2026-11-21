import { createHash } from "node:crypto"

// A keyless Gemini wire fixture for the actual gateway adapter. It delegates
// work to Compa; the normal fake chat upstream decides which real tool runs.
export function attachFakeGemini(server, observed) {
  const clients = new Set()
  observed.call = {
    sessions: 0,
    inputBytes: 0,
    updates: [],
    spokenAnswers: 0,
    stopped: 0,
  }
  const frame = (socket, opcode, payload) => {
    const data = Buffer.isBuffer(payload)
      ? payload
      : Buffer.from(JSON.stringify(payload))
    const header = Buffer.alloc(data.length < 126 ? 2 : 4)
    header[0] = 0x80 | opcode
    if (data.length < 126) header[1] = data.length
    else {
      header[1] = 126
      header.writeUInt16BE(data.length, 2)
    }
    socket.write(Buffer.concat([header, data]))
  }
  const send = (client, message) => frame(client.socket, 1, message)
  const delegate = (client, id, request) => {
    send(client, { serverContent: { inputTranscription: { text: request } } })
    send(client, {
      toolCall: {
        functionCalls: [{ id, name: "delegate", args: { request } }],
      },
    })
  }
  const output = (client, text) =>
    send(client, {
      serverContent: {
        outputTranscription: { text },
        modelTurn: {
          parts: [
            {
              inlineData: {
                mimeType: "audio/pcm;rate=24000",
                data: Buffer.alloc(960).toString("base64"),
              },
            },
          ],
        },
      },
    })
  const message = (client, value) => {
    if (value.setup) {
      observed.call.sessions++
      send(client, {
        setupComplete: { sessionId: `uat-gemini-${observed.call.sessions}` },
      })
      delegate(client, "uat-call-write", "UAT_CALL_WRITE")
    }
    if (value.realtimeInput?.audio)
      observed.call.inputBytes += Buffer.from(
        value.realtimeInput.audio.data,
        "base64",
      ).length
    for (const response of value.toolResponse?.functionResponses ?? []) {
      const content = response.response?.content ?? ""
      observed.call.updates.push({
        id: response.id,
        content,
        scheduling: response.scheduling,
        continuing: response.willContinue,
      })
      if (content.startsWith("Result:") || content.startsWith("Question:"))
        output(client, content)
      if (content.includes("UAT_CALL_WRITE_COMPLETE") && client.stage === 0) {
        client.stage = 1
        delegate(client, "uat-call-ask", "UAT_CALL_ASK")
      }
      if (content.startsWith("Question:") && client.stage === 1) {
        client.stage = 2
        observed.call.spokenAnswers++
        delegate(client, "uat-call-answer", "Blue")
      }
      if (content.includes("UAT_CALL_ASK_COMPLETE") && client.stage === 2) {
        client.stage = 3
        delegate(client, "uat-call-stop", "UAT_CALL_STOP")
      }
      if (content.includes("Stopped.")) observed.call.stopped++
    }
  }
  const consume = (client, chunk) => {
    client.buffer = Buffer.concat([client.buffer, chunk])
    for (;;) {
      const data = client.buffer
      if (data.length < 2) return
      let size = data[1] & 127
      let offset = 2
      if (size === 126) {
        if (data.length < 4) return
        size = data.readUInt16BE(2)
        offset = 4
      }
      if (size === 127) {
        if (data.length < 10) return
        const large = data.readBigUInt64BE(2)
        if (large > 512n * 1024n) return client.socket.destroy()
        size = Number(large)
        offset = 10
      }
      const masked = Boolean(data[1] & 128)
      if (size > 512 * 1024) return client.socket.destroy()
      if (data.length < offset + (masked ? 4 : 0) + size) return
      const mask = data.subarray(offset, offset + 4)
      const body = Buffer.from(
        data.subarray(
          offset + (masked ? 4 : 0),
          offset + (masked ? 4 : 0) + size,
        ),
      )
      if (masked) for (let i = 0; i < body.length; i++) body[i] ^= mask[i % 4]
      client.buffer = data.subarray(offset + (masked ? 4 : 0) + size)
      const opcode = data[0] & 15
      if (opcode === 8) {
        frame(client.socket, 8, body)
        client.socket.end()
        return
      }
      if (opcode === 9) {
        frame(client.socket, 10, body)
        continue
      }
      if (opcode !== 1 && opcode !== 0) continue
      client.parts.push(body)
      if (client.parts.reduce((sum, part) => sum + part.length, 0) > 512 * 1024)
        return client.socket.destroy()
      if (!(data[0] & 128)) continue
      try {
        message(
          client,
          JSON.parse(Buffer.concat(client.parts).toString("utf8")),
        )
      } catch {
        client.socket.destroy()
        return
      }
      client.parts = []
    }
  }
  server.on("upgrade", (request, socket, head) => {
    if (!request.url?.includes(".GenerativeService.BidiGenerateContent")) {
      socket.destroy()
      return
    }
    const key = request.headers["sec-websocket-key"]
    if (!key) {
      socket.destroy()
      return
    }
    const accept = createHash("sha1")
      .update(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")
      .digest("base64")
    socket.write(
      `HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${accept}\r\n\r\n`,
    )
    const client = { socket, buffer: Buffer.alloc(0), parts: [], stage: 0 }
    clients.add(client)
    socket.on("data", (data) => consume(client, data))
    socket.on("close", () => clients.delete(client))
    socket.on("error", () => clients.delete(client))
    if (head.length) consume(client, head)
  })
  return () => {
    for (const client of clients) client.socket.destroy()
    clients.clear()
  }
}
