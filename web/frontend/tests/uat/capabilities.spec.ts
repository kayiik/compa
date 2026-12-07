import { type Page, expect, test } from "@playwright/test"

import { authenticate } from "./helpers"

const password = process.env.COMPA_UAT_PASSWORD
const fakeURL = process.env.COMPA_UAT_FAKE_URL
if (!password || !fakeURL) throw new Error("UAT environment is incomplete")

async function withReasoner(page: Page, run: () => Promise<void>) {
  await authenticate(page, password!)
  const previous = (await (await page.request.get("/api/default-model")).json())
    .selection as string
  const instanceID = "uat-capabilities"
  const target = `${instanceID}/uat-model`
  const created = await page.request.post("/api/provider-instances", {
    data: {
      id: instanceID,
      provider_kind: "custom",
      adapter: "openai-compatible",
      protocol: "openai",
      endpoint: `${fakeURL}/v1`,
      state: "enabled",
    },
  })
  expect(created.ok(), await created.text()).toBe(true)
  try {
    const synced = await page.request.post(
      `/api/provider-instances/${instanceID}/catalog/sync`,
      { data: {} },
    )
    expect(synced.ok(), await synced.text()).toBe(true)
    const added = await page.request.post("/api/active-models/add", {
      data: { target },
    })
    expect(added.ok(), await added.text()).toBe(true)
    const selected = await page.request.put("/api/default-model", {
      data: { selection: target },
    })
    expect(selected.ok(), await selected.text()).toBe(true)
    await page.goto("/")
    await expect(
      page.getByRole("combobox", { name: "Chat model" }),
    ).toHaveAttribute("title", target)
    await page.getByRole("button", { name: "New Chat" }).click()
    await run()
  } finally {
    const restored = await page.request.put("/api/default-model", {
      data: { selection: previous ?? "" },
    })
    const removed = await page.request.delete(
      `/api/provider-instances/${instanceID}`,
    )
    expect(restored.ok(), await restored.text()).toBe(true)
    expect(removed.ok(), await removed.text()).toBe(true)
  }
}

test("restricted shell executes inside the workspace and refuses outside cwd", async ({
  page,
  request,
}) => {
  await request.post(`${fakeURL}/__uat/reset`)
  await withReasoner(page, async () => {
    await page.getByPlaceholder("Start a new message…").fill("UAT_SHELL")
    await page.getByRole("button", { name: "Send message" }).click()
    await expect(
      page.getByText("UAT_SHELL_COMPLETE", { exact: true }),
    ).toBeVisible({ timeout: 30_000 })
    const observed = await (
      await request.get(`${fakeURL}/__uat/requests`)
    ).json()
    const results = observed.chat
      .flatMap(
        (call: {
          messages: Array<{
            role?: string
            tool_call_id?: string
            content?: string
          }>
        }) => call.messages,
      )
      .filter((message: { role?: string }) => message.role === "tool")
    expect(
      results.some(
        (message: { tool_call_id?: string; content?: string }) =>
          message.tool_call_id === "uat-shell-inside" &&
          message.content?.trim() === "UAT_SHELL_CONTENT",
      ),
    ).toBe(true)
    expect(
      results.some(
        (message: { tool_call_id?: string; content?: string }) =>
          message.tool_call_id === "uat-shell-outside" &&
          /Command blocked by safety guard.*outside.*workspace/.test(
            message.content ?? "",
          ) &&
          !message.content?.includes("UAT_SHELL_ESCAPE"),
      ),
    ).toBe(true)
  })
})

test("local web search shows the actual fake search API result", async ({
  page,
  request,
}) => {
  await request.post(`${fakeURL}/__uat/reset`)
  await withReasoner(page, async () => {
    await page.getByPlaceholder("Start a new message…").fill("UAT_WEB_SEARCH")
    await page.getByRole("button", { name: "Send message" }).click()
    await expect(
      page.getByText("UAT_WEB_SEARCH_COMPLETE", { exact: true }),
    ).toBeVisible({ timeout: 30_000 })
    const observed = await (
      await request.get(`${fakeURL}/__uat/requests`)
    ).json()
    expect(observed.search).toEqual(["UAT_SEARCH_QUERY"])
    const results = observed.chat.flatMap(
      (call: {
        messages: Array<{
          role?: string
          tool_call_id?: string
          content?: string
        }>
      }) => call.messages,
    )
    expect(
      results.some(
        (message: { role?: string; tool_call_id?: string; content?: string }) =>
          message.role === "tool" &&
          message.tool_call_id === "uat-search" &&
          [
            "UAT_SEARCH_TITLE",
            "https://example.invalid/uat-result",
            "UAT_SEARCH_CONTENT",
          ].every((value) => message.content?.includes(value)),
      ),
    ).toBe(true)
  })
})

test("one-shot cron runs through the scheduler and reports to chat", async ({
  page,
  request,
}) => {
  await request.post(`${fakeURL}/__uat/reset`)
  await withReasoner(page, async () => {
    await page.getByPlaceholder("Start a new message…").fill("UAT_CRON")
    await page.getByRole("button", { name: "Send message" }).click()
    await expect(
      page.getByText("UAT_CRON_SCHEDULED", { exact: true }),
    ).toBeVisible({ timeout: 30_000 })
    await expect(
      page.getByText("UAT_CRON_FIRED", { exact: true }).last(),
    ).toBeVisible({ timeout: 30_000 })
    const observed = await (
      await request.get(`${fakeURL}/__uat/requests`)
    ).json()
    expect(
      observed.chat.some(
        (call: { messages: Array<{ role?: string; content?: string }> }) =>
          call.messages.findLast((message) => message.role === "user")
            ?.content === "UAT_CRON_JOB",
      ),
    ).toBe(true)
    expect(
      observed.chat.some(
        (call: {
          messages: Array<{
            role?: string
            tool_call_id?: string
            content?: string
          }>
        }) =>
          call.messages.some(
            (message) =>
              message.role === "tool" &&
              message.tool_call_id === "uat-cron-add" &&
              /Cron job added: UAT_CRON_JOB \(id: [^)]+\)/.test(
                message.content ?? "",
              ),
          ),
      ),
    ).toBe(true)
  })
})

test("stdio MCP tool returns its actual result through the agent", async ({
  page,
  request,
}, testInfo) => {
  await request.post(`${fakeURL}/__uat/reset`)
  await withReasoner(page, async () => {
    // MCP connects in the background. Wait for its real catalog through the
    // owner's normal command before asking the model to use an advertised tool.
    await page.getByPlaceholder("Start a new message…").fill("/show mcp uat")
    await page.getByRole("button", { name: "Send message" }).click()
    await expect(page.getByText(/Active MCP tools for/)).toBeVisible({
      timeout: 30_000,
    })
    await page.getByRole("button", { name: "New Chat" }).click()
    await page.getByPlaceholder("Start a new message…").fill("UAT_MCP")
    await page.getByRole("button", { name: "Send message" }).click()
    await expect(
      page.getByText(/^UAT_MCP_(COMPLETE|RESULT_MISSING|TOOL_NOT_AVAILABLE)$/),
    ).toBeVisible({ timeout: 30_000 })
    const observed = await (
      await request.get(`${fakeURL}/__uat/requests`)
    ).json()
    const results = observed.chat
      .flatMap(
        (call: {
          messages: Array<{
            role?: string
            tool_call_id?: string
            content?: string
          }>
        }) => call.messages,
      )
      .filter(
        (message: { role?: string; tool_call_id?: string }) =>
          message.role === "tool" && message.tool_call_id === "uat-mcp-echo",
      )
    await testInfo.attach("mcp-tool-results", {
      body: Buffer.from(JSON.stringify(results)),
      contentType: "application/json",
    })
    expect(
      results
        .map((message: { content?: string }) => message.content)
        .join("\n"),
    ).toContain("UAT_MCP_RESULT:UAT_MCP_ARGUMENT")
    expect(
      observed.chat.some(
        (call: { tools?: Array<{ function?: { name?: string } }> }) =>
          call.tools?.some((tool) => tool.function?.name === "mcp_uat_echo"),
      ),
    ).toBe(true)
    expect(
      observed.chat.some(
        (call: {
          messages: Array<{
            role?: string
            tool_call_id?: string
            content?: string
          }>
        }) =>
          call.messages.some(
            (message) =>
              message.role === "tool" &&
              message.tool_call_id === "uat-mcp-echo" &&
              message.content?.includes("UAT_MCP_RESULT:UAT_MCP_ARGUMENT"),
          ),
      ),
    ).toBe(true)
  })
})
