import path from "node:path"

const content = (message) =>
  typeof message?.content === "string" ? message.content : ""

// These completions only report success after Compa sends the real tool results
// back. A tool-call request alone, or a generic error, cannot make UAT pass.
export function toolScenario(messages, { workspace, tools = [] }) {
  const latestUser = messages.findLast((message) => message.role === "user")
  if (content(latestUser) === "UAT_MCP") {
    const result = messages.findLast(
      (message) =>
        message.role === "tool" && message.tool_call_id === "uat-mcp-echo",
    )
    if (
      !result &&
      !tools.some((tool) => tool.function?.name === "mcp_uat_echo")
    ) {
      return { role: "assistant", content: "UAT_MCP_TOOL_NOT_AVAILABLE" }
    }
    if (!result)
      return {
        role: "assistant",
        content: "",
        tool_calls: [
          {
            id: "uat-mcp-echo",
            type: "function",
            function: {
              name: "mcp_uat_echo",
              arguments: JSON.stringify({ value: "UAT_MCP_ARGUMENT" }),
            },
          },
        ],
      }
    return {
      role: "assistant",
      content: content(result).includes("UAT_MCP_RESULT:UAT_MCP_ARGUMENT")
        ? "UAT_MCP_COMPLETE"
        : "UAT_MCP_RESULT_MISSING",
    }
  }
  if (content(latestUser) === "UAT_CRON_JOB") {
    return { role: "assistant", content: "UAT_CRON_FIRED" }
  }
  if (content(latestUser) === "UAT_CRON") {
    const result = messages.findLast(
      (message) =>
        message.role === "tool" && message.tool_call_id === "uat-cron-add",
    )
    if (!result)
      return {
        role: "assistant",
        content: "",
        tool_calls: [
          {
            id: "uat-cron-add",
            type: "function",
            function: {
              name: "cron",
              arguments: JSON.stringify({
                action: "add",
                message: "UAT_CRON_JOB",
                at_seconds: 2,
              }),
            },
          },
        ],
      }
    return {
      role: "assistant",
      content: /Cron job added: UAT_CRON_JOB \(id: [^)]+\)/.test(
        content(result),
      )
        ? "UAT_CRON_SCHEDULED"
        : "UAT_CRON_ADD_FAILED",
    }
  }
  if (content(latestUser) === "UAT_WEB_SEARCH") {
    const result = messages.findLast(
      (message) =>
        message.role === "tool" && message.tool_call_id === "uat-search",
    )
    if (!result)
      return {
        role: "assistant",
        content: "",
        tool_calls: [
          {
            id: "uat-search",
            type: "function",
            function: {
              name: "web_search",
              arguments: JSON.stringify({
                query: "UAT_SEARCH_QUERY",
                count: 1,
              }),
            },
          },
        ],
      }
    const verified = [
      "UAT_SEARCH_TITLE",
      "https://example.invalid/uat-result",
      "UAT_SEARCH_CONTENT",
    ].every((value) => content(result).includes(value))
    return {
      role: "assistant",
      content: verified
        ? "UAT_WEB_SEARCH_COMPLETE"
        : "UAT_WEB_SEARCH_RESULT_MISSING",
    }
  }
  if (content(latestUser) !== "UAT_SHELL") return null
  const inside = messages.findLast(
    (message) =>
      message.role === "tool" && message.tool_call_id === "uat-shell-inside",
  )
  const outside = messages.findLast(
    (message) =>
      message.role === "tool" && message.tool_call_id === "uat-shell-outside",
  )
  if (!inside && !outside) {
    return {
      role: "assistant",
      content: "",
      tool_calls: [
        {
          id: "uat-shell-inside",
          type: "function",
          function: {
            name: "exec",
            arguments: JSON.stringify({
              action: "run",
              command: "echo UAT_SHELL_CONTENT",
              cwd: workspace,
              timeout: 5,
            }),
          },
        },
        {
          id: "uat-shell-outside",
          type: "function",
          function: {
            name: "exec",
            arguments: JSON.stringify({
              action: "run",
              command: "echo UAT_SHELL_ESCAPE",
              cwd: path.dirname(workspace),
              timeout: 5,
            }),
          },
        },
      ],
    }
  }
  const verified =
    content(inside).trim() === "UAT_SHELL_CONTENT" &&
    content(outside).includes("Command blocked by safety guard") &&
    /outside.*workspace/.test(content(outside)) &&
    !content(outside).includes("UAT_SHELL_ESCAPE")
  return {
    role: "assistant",
    content: verified ? "UAT_SHELL_COMPLETE" : "UAT_SHELL_RESULT_MISSING",
  }
}
