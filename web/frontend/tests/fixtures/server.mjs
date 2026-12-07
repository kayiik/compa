import { createHash } from "node:crypto"
import { mkdtemp, readFile, writeFile } from "node:fs/promises"
import { createServer } from "node:http"
import { tmpdir } from "node:os"
import { extname, join } from "node:path"

const root = new URL("../../dist/", import.meta.url).pathname.replace(
  /^\/(.:\/)/,
  "$1",
)
const initialState = JSON.parse(
  await readFile(new URL("./management.json", import.meta.url), "utf8"),
)
const state = structuredClone(initialState)
const stateDir = await mkdtemp(join(tmpdir(), "compa-ui-fixture-"))
const statePath = join(stateDir, "management.json")
const persist = () => writeFile(statePath, JSON.stringify(state, null, 2))
await persist()
const json = (res, body) => {
  res.writeHead(200, { "content-type": "application/json" })
  res.end(JSON.stringify(body))
}
const reject = (res, message) => {
  res.writeHead(400, { "content-type": "text/plain; charset=utf-8" })
  res.end(`${message}\n`)
}
const readBody = async (req) => {
  let body = ""
  for await (const chunk of req) body += chunk
  return body
}
const requestListener = async (req, res) => {
  const url = new URL(req.url ?? "/", "http://fixture")
  const { pathname } = url
  if (pathname === "/__fixture/reset" && req.method === "POST") {
    Object.assign(state, structuredClone(initialState))
    delete state.gatewayStatus
    delete state.voice
    wsReceived.splice(0, wsReceived.length)
    callReceived.splice(0, callReceived.length)
    await persist()
    return json(res, { status: "ok" })
  }
  if (pathname === "/api/auth/status")
    return json(res, { authenticated: true, initialized: true })
  if (pathname === "/api/gateway/status")
    return json(res, {
      gateway_status: state.gatewayStatus ?? "stopped",
      gateway_start_allowed: true,
    })
  if (pathname === "/api/gateway/stop" && req.method === "POST") {
    state.gatewayStatus = "stopped"
    return json(res, { status: "ok" })
  }
  if (pathname === "/api/gateway/start" && req.method === "POST") {
    state.gatewayStatus = "running"
    return json(res, { status: "ok" })
  }
  if (pathname === "/api/sessions") return json(res, [])
  if (pathname === "/api/voice/config") {
    if (req.method === "PUT") state.voice = JSON.parse(await readBody(req))
    return json(res, {
      ok: true,
      config: state.voice ?? {
        enabled: false,
        mode: "push_to_talk",
        stt_target: "",
        tts_target: "",
        stt_via_chat: false,
        tts_voice: "",
        echo_transcription: false,
      },
    })
  }
  if (pathname === "/api/voice/options")
    return json(res, { stt: [], tts: [], stt_chat: [] })
  if (pathname === "/api/voice/call/test") return json(res, { ok: true })
  if (pathname === "/__fixture/call/config" && req.method === "POST") {
    state.voice = {
      enabled: true,
      mode: "push_to_talk",
      stt_target: "fixture/stt",
      tts_target: "fixture/tts",
      speak_replies: false,
      stt_via_chat: false,
      tts_voice: "",
      echo_transcription: false,
      call: {
        target: "fixture/gemini-live",
        voice: "Puck",
        language: "en",
        max_minutes: 5,
        idle_seconds: 30,
        fallback: "none",
        protocol: "gemini-live",
      },
    }
    return json(res, { ok: true })
  }
  if (pathname === "/api/channels/catalog")
    return json(res, {
      channels: [
        { name: "slack", config_key: "slack" },
        { name: "web", config_key: "web" },
      ],
    })
  if (pathname === "/api/config" && req.method === "GET")
    return json(res, { channel_list: { web: { enabled: true } } })
  if (pathname === "/api/extension")
    return json(res, {
      has_secret: false,
      status: "not_configured",
      providers: [],
    })
  if (
    pathname === "/api/provider-instances/auto-connect-free" &&
    req.method === "POST"
  )
    return json(res, state.free_test)
  if (pathname === "/api/provider-instances" && req.method === "GET")
    return json(res, { instances: state.instances })
  if (pathname === "/api/provider-targets")
    return json(res, {
      targets:
        url.searchParams.get("all") === "true"
          ? state.targets
          : state.targets.filter((target) =>
              state.active_models.includes(target.target),
            ),
    })
  if (pathname === "/api/active-models")
    return json(res, {
      active_models: state.active_models,
      total: state.active_models.length,
    })
  if (pathname === "/api/provider-instances/catalogs")
    return json(res, { catalogs: state.catalogs })
  if (pathname === "/api/model-routes" && req.method === "GET")
    return json(res, { routes: state.routes })
  if (pathname === "/api/provider-roster")
    return json(res, {
      providers: state.providers,
    })
  if (pathname === "/api/m4/rooms") return json(res, { rooms: [] })
  if (pathname === "/api/m4/playbooks") return json(res, { playbooks: [] })
  if (pathname === "/api/m4/templates")
    return json(res, {
      templates: [
        {
          id: "morning-brief",
          name: "Morning Brief",
          description: "Summarize the day",
          markdown: "# Morning Brief",
        },
        {
          id: "pr-triage",
          name: "PR Triage",
          description: "Rank pull requests",
          markdown: "# PR Triage",
        },
        {
          id: "web-researcher",
          name: "Web Researcher",
          description: "Research and cite",
          markdown: "# Web Researcher",
        },
        {
          id: "doc-cleaner",
          name: "Doc Cleaner",
          description: "Clean documents",
          markdown: "# Doc Cleaner",
        },
        {
          id: "qa-reviewer",
          name: "QA Reviewer",
          description: "Add acceptance checks",
          markdown: "# QA Reviewer",
        },
      ],
    })
  if (pathname === "/api/m4/routines") return json(res, { routines: [] })
  if (pathname === "/api/m4/connectors")
    return json(res, {
      connectors: [
        {
          id: "github",
          name: "GitHub",
          description: "Read pull requests",
          read_only: true,
          status: "available",
          configured: false,
        },
        {
          id: "mail",
          name: "Mail",
          description: "Read mail",
          read_only: true,
          status: "available",
          configured: false,
        },
        {
          id: "calendar",
          name: "Calendar",
          description: "Read calendar",
          read_only: true,
          status: "available",
          configured: false,
        },
        {
          id: "drive",
          name: "Drive",
          description: "Read documents",
          read_only: true,
          status: "available",
          configured: false,
        },
        {
          id: "notion",
          name: "Notion",
          description: "Read workspace",
          read_only: true,
          status: "available",
          configured: false,
        },
      ],
    })
  if (pathname === "/api/m4/onboarding")
    return json(res, {
      free_providers: [
        { id: "pollinations", name: "Pollinations", status: "available" },
      ],
      local_providers: [
        { id: "ollama", name: "Ollama", endpoint: "http://127.0.0.1:11434" },
      ],
      extension_plan: "optional",
    })
  if (pathname === "/api/default-model") {
    if (req.method === "PUT") {
      const selection = String(JSON.parse(await readBody(req)).selection ?? "")
      const selectable =
        selection === "" ||
        state.targets.some((target) => target.target === selection) ||
        state.routes.some((route) => route.name === selection)
      if (!selectable)
        return reject(res, `selection "${selection}" does not resolve`)
      state.default_model = selection
      await persist()
    }
    return json(res, { selection: state.default_model })
  }
  if (pathname.endsWith("/catalog/sync")) {
    if ((await readBody(req)) !== "{}") {
      res.writeHead(400)
      return res.end("sync body must be empty")
    }
    return json(res, { models: [] })
  }
  if (pathname.startsWith("/api/provider-instances/") && req.method === "PUT") {
    const update = JSON.parse(await readBody(req))
    const current = state.instances.find((item) => item.id === update.id)
    if (!current) return reject(res, "provider instance not found")
    current.endpoint = update.endpoint
    current.state = update.state
    if (update.runtime && Object.keys(update.runtime).length > 0)
      current.runtime = update.runtime
    else delete current.runtime
    await persist()
    return json(res, { status: "ok", instance: current })
  }
  if (pathname.startsWith("/api/model-routes/")) {
    if (req.method === "PUT") {
      const route = JSON.parse(await readBody(req))
      state.routes = state.routes.map((item) =>
        item.name === route.name ? route : item,
      )
      await persist()
    }
    return json(res, { status: "ok" })
  }
  // Test hooks for the chat WebSocket: push server frames in, read client
  // frames out. The chat socket speaks only small JSON text frames.
  if (pathname === "/__fixture/ws/push" && req.method === "POST") {
    const { session_id, type, payload } = JSON.parse(
      (await readBody(req)) || "{}",
    )
    let sent = 0
    for (const client of wsClients) {
      if (client.kind !== "chat") continue
      if (session_id && client.sessionId !== session_id) continue
      // The client keys cards by session, as the real gateway does.
      wsSend(client.socket, {
        type,
        session_id: client.sessionId,
        payload,
        timestamp: Date.now(),
      })
      sent += 1
    }
    return json(res, { sent })
  }
  if (pathname === "/__fixture/call/push" && req.method === "POST") {
    const { type, payload } = JSON.parse(await readBody(req))
    for (const client of wsClients)
      if (client.kind === "call")
        wsSend(client.socket, { type, session_id: client.sessionId, payload })
    return json(res, { ok: true })
  }
  if (pathname === "/__fixture/call/received")
    return json(res, callReceived.splice(0))
  if (pathname === "/__fixture/ws/received") {
    const out = wsReceived.splice(0, wsReceived.length)
    return json(res, out)
  }
  if (pathname === "/__fixture/ws/sockets") {
    return json(
      res,
      [...wsClients]
        .filter((client) => client.kind === "chat")
        .map((client) => ({ session: client.sessionId })),
    )
  }
  const path =
    pathname === "/" || pathname === "/models"
      ? "index.html"
      : pathname.slice(1)
  try {
    const data = await readFile(join(root, path))
    const types = {
      ".html": "text/html",
      ".js": "text/javascript",
      ".css": "text/css",
      ".svg": "image/svg+xml",
      ".png": "image/png",
      ".ico": "image/x-icon",
      ".woff2": "font/woff2",
    }
    res.writeHead(200, {
      "content-type": types[extname(path)] || "application/octet-stream",
    })
    res.end(data)
  } catch {
    const data = await readFile(join(root, "index.html"))
    res.writeHead(200, { "content-type": "text/html" })
    res.end(data)
  }
}

const server = createServer(requestListener)

// Minimal WebSocket server for the chat socket: text frames only, which is
// all the chat protocol uses. Lets the prompts spec push approval.create
// and question.create frames and read back what the UI sends.
const wsClients = new Set()
const wsReceived = []
const callReceived = []

function callMessage(client, message) {
  callReceived.push(message)
  const send = (type, payload) =>
    wsSend(client.socket, {
      type,
      session_id: client.sessionId,
      payload,
      timestamp: Date.now(),
    })
  if (message.type === "call.start") {
    send("call.started", {
      call_id: "call-fixture",
      session_id: client.sessionId,
      provider: "google",
      model: "gemini-live",
    })
    send("call.state", { state: "listening" })
    send("call.caption", {
      speaker: "owner",
      text: "Review the build",
      start_ms: 0,
      end_ms: 200,
    })
    send("call.caption", {
      speaker: "assistant",
      text: "Checking the build",
      start_ms: 200,
      end_ms: 400,
    })
    send("call.task", {
      task_id: "fixture-task",
      request: "Review the build",
      revision: 1,
      status: "running",
    })
    send("call.state", { state: "working" })
  } else if (message.type === "call.mute")
    send("call.state", { state: "working", muted: message.payload.muted })
  else if (message.type === "call.stop_task") {
    send("call.task", {
      task_id: "fixture-task",
      request: "Review the build",
      revision: 1,
      status: "running",
      stop_requested: true,
    })
    setTimeout(
      () =>
        send("call.task", {
          task_id: "fixture-task",
          request: "Review the build",
          revision: 1,
          status: "stopped",
        }),
      30,
    )
  } else if (message.type === "call.end")
    send("call.ended", {
      reason: "owner",
      duration_s: 12,
      usage_s: 0,
      confirmed: true,
      fallback: "none",
    })
  else if (message.type === "ping") send("pong")
}

function wsSend(socket, message) {
  const data = Buffer.from(JSON.stringify(message))
  const header = Buffer.alloc(data.length < 126 ? 2 : 4)
  header[0] = 0x81
  if (data.length < 126) {
    header[1] = data.length
  } else {
    header[1] = 126
    header.writeUInt16BE(data.length, 2)
  }
  socket.write(Buffer.concat([header, data]))
}

function wsHandleData(client, chunk) {
  client.buffer = Buffer.concat([client.buffer, chunk])
  for (;;) {
    const buffer = client.buffer
    if (buffer.length < 2) return
    const opcode = buffer[0] & 0x0f
    const masked = (buffer[1] & 0x80) !== 0
    let length = buffer[1] & 0x7f
    let offset = 2
    if (length === 126) {
      if (buffer.length < 4) return
      length = buffer.readUInt16BE(2)
      offset = 4
    } else if (length === 127) {
      return client.socket.destroy()
    }
    const mask = masked ? 4 : 0
    if (buffer.length < offset + mask + length) return
    let payload = buffer.subarray(offset + mask, offset + mask + length)
    if (masked) {
      const key = buffer.subarray(offset, offset + 4)
      payload = Buffer.from(payload.map((byte, i) => byte ^ key[i % 4]))
    }
    client.buffer = buffer.subarray(offset + mask + length)
    if (opcode === 0x8) {
      wsClients.delete(client)
      client.socket.destroy()
      return
    }
    if (opcode === 0x9) {
      const pong = Buffer.from([0x8a, 0x00])
      client.socket.write(pong)
      continue
    }
    if (opcode !== 0x1) continue
    try {
      if (client.kind === "call") {
        callMessage(client, JSON.parse(payload.toString("utf8")))
        continue
      }
      wsReceived.push({
        session: client.sessionId,
        message: JSON.parse(payload.toString("utf8")),
      })
    } catch {
      // Not JSON: nothing the prompts spec sends.
    }
  }
}

server.on("upgrade", (req, socket) => {
  const url = new URL(req.url ?? "/", "http://fixture")
  if (url.pathname !== "/web/ws" && url.pathname !== "/web/call") {
    socket.destroy()
    return
  }
  const key = req.headers["sec-websocket-key"]
  if (!key) {
    socket.destroy()
    return
  }
  // RFC 6455 §1.3 magic string.
  const accept = createHash("sha1")
    .update(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")
    .digest("base64")
  socket.write(
    "HTTP/1.1 101 Switching Protocols\r\n" +
      "Upgrade: websocket\r\n" +
      "Connection: Upgrade\r\n" +
      `Sec-WebSocket-Accept: ${accept}\r\n\r\n`,
  )
  const client = {
    socket,
    sessionId: url.searchParams.get("session_id") ?? "",
    buffer: Buffer.alloc(0),
    kind: url.pathname === "/web/call" ? "call" : "chat",
  }
  wsClients.add(client)
  socket.on("data", (chunk) => wsHandleData(client, chunk))
  socket.on("close", () => wsClients.delete(client))
  socket.on("error", () => wsClients.delete(client))
})

server.listen(4178, "127.0.0.1")
