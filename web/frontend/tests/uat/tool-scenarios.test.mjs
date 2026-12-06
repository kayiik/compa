import assert from "node:assert/strict"
import path from "node:path"

import test from "node:test"

import { toolScenario } from "./tool-scenarios.mjs"

test("MCP fixture cannot complete without the actual tool result", () => {
  const options = {
    workspace: path.resolve("fixture-home", "workspace"),
    tools: [{ function: { name: "mcp_uat_echo" } }],
  }
  const user = { role: "user", content: "UAT_MCP" }
  assert.equal(
    toolScenario([user], { workspace: options.workspace }).content,
    "UAT_MCP_TOOL_NOT_AVAILABLE",
  )
  const call = toolScenario([user], options).tool_calls[0]
  assert.equal(call.function.name, "mcp_uat_echo")
  assert.deepEqual(JSON.parse(call.function.arguments), {
    value: "UAT_MCP_ARGUMENT",
  })
  assert.equal(
    toolScenario(
      [
        user,
        { role: "tool", tool_call_id: "uat-mcp-echo", content: "unknown tool" },
      ],
      options,
    ).content,
    "UAT_MCP_RESULT_MISSING",
  )
  assert.equal(
    toolScenario(
      [
        user,
        {
          role: "tool",
          tool_call_id: "uat-mcp-echo",
          content: "UAT_MCP_RESULT:UAT_MCP_ARGUMENT",
        },
      ],
      options,
    ).content,
    "UAT_MCP_COMPLETE",
  )
})

test("cron fixture distinguishes scheduling from the actual fired job", () => {
  const options = { workspace: path.resolve("fixture-home", "workspace") }
  const user = { role: "user", content: "UAT_CRON" }
  const call = toolScenario([user], options).tool_calls[0]
  assert.equal(call.function.name, "cron")
  assert.deepEqual(JSON.parse(call.function.arguments), {
    action: "add",
    message: "UAT_CRON_JOB",
    at_seconds: 2,
  })
  assert.equal(
    toolScenario(
      [user, { role: "tool", tool_call_id: "uat-cron-add", content: "Error" }],
      options,
    ).content,
    "UAT_CRON_ADD_FAILED",
  )
  assert.equal(
    toolScenario(
      [
        user,
        {
          role: "tool",
          tool_call_id: "uat-cron-add",
          content: "Cron job added: UAT_CRON_JOB (id: fixture-job)",
        },
      ],
      options,
    ).content,
    "UAT_CRON_SCHEDULED",
  )
  assert.equal(
    toolScenario([{ role: "user", content: "UAT_CRON_JOB" }], options).content,
    "UAT_CRON_FIRED",
  )
})

test("search fixture requires the actual title, URL and snippet", () => {
  const user = { role: "user", content: "UAT_WEB_SEARCH" }
  const options = { workspace: path.resolve("fixture-home", "workspace") }
  const call = toolScenario([user], options).tool_calls[0]
  assert.equal(call.function.name, "web_search")
  assert.deepEqual(JSON.parse(call.function.arguments), {
    query: "UAT_SEARCH_QUERY",
    count: 1,
  })
  const result = (content) => ({
    role: "tool",
    tool_call_id: "uat-search",
    content,
  })
  assert.equal(
    toolScenario([user, result("generic error")], options).content,
    "UAT_WEB_SEARCH_RESULT_MISSING",
  )
  assert.equal(
    toolScenario(
      [
        user,
        result(
          "UAT_SEARCH_TITLE https://example.invalid/uat-result UAT_SEARCH_CONTENT",
        ),
      ],
      options,
    ).content,
    "UAT_WEB_SEARCH_COMPLETE",
  )
})

test("shell fixture requires actual stdout and a specific workspace refusal", () => {
  const workspace = path.resolve("fixture-home", "workspace")
  const user = { role: "user", content: "UAT_SHELL" }
  const call = toolScenario([user], { workspace })
  assert.equal(call.tool_calls.length, 2)
  assert.equal(JSON.parse(call.tool_calls[0].function.arguments).cwd, workspace)
  assert.equal(
    JSON.parse(call.tool_calls[1].function.arguments).cwd,
    path.dirname(workspace),
  )
  const result = (id, content) => ({ role: "tool", tool_call_id: id, content })
  const inside = result("uat-shell-inside", "UAT_SHELL_CONTENT\r\n")
  assert.equal(
    toolScenario([user, inside, result("uat-shell-outside", "generic error")], {
      workspace,
    }).content,
    "UAT_SHELL_RESULT_MISSING",
  )
  assert.equal(
    toolScenario(
      [user, inside, result("uat-shell-outside", "UAT_SHELL_ESCAPE")],
      { workspace },
    ).content,
    "UAT_SHELL_RESULT_MISSING",
  )
  assert.equal(
    toolScenario(
      [
        user,
        inside,
        result(
          "uat-shell-outside",
          "Error: Command blocked by safety guard (access denied: path is outside the workspace)",
        ),
      ],
      { workspace },
    ).content,
    "UAT_SHELL_COMPLETE",
  )
})
