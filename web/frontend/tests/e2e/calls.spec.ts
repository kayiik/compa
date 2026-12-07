import { expect, test } from "@playwright/test"

test.use({
  launchOptions: {
    args: [
      "--use-fake-device-for-media-stream",
      "--use-fake-ui-for-media-stream",
    ],
  },
  permissions: ["microphone"],
})

test("call panel keeps controls, captions, approvals and Stop in the current chat", async ({
  page,
  request,
}, info) => {
  await request.post("/__fixture/reset")
  await request.post("/api/gateway/start")
  await request.post("/__fixture/call/config")
  await page.addInitScript(() =>
    localStorage.setItem(
      "compa-tour-state",
      JSON.stringify({ currentStep: "completed", isActive: false }),
    ),
  )
  await page.goto("/")
  await page.getByRole("button", { name: "Call", exact: true }).click()
  const panel = page.getByRole("region", { name: "Voice call", exact: true })
  await expect(panel).toBeVisible()
  await expect(panel.getByRole("log")).toContainText("Checking the build")
  await expect(panel.getByRole("list", { name: "Call tasks" })).toContainText(
    "Review the build",
  )
  await panel.getByRole("button", { name: /^Mute/ }).click()
  await expect(panel.getByRole("button", { name: /^Unmute/ })).toHaveAttribute(
    "aria-pressed",
    "true",
  )
  await page.screenshot({
    path: info.outputPath("call-panel-light.png"),
    fullPage: true,
    animations: "disabled",
  })
  await page.getByRole("button", { name: "Switch to dark theme" }).click()
  await page.screenshot({
    path: info.outputPath("call-panel-dark.png"),
    fullPage: true,
    animations: "disabled",
  })
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBe(true)

  await request.post("/__fixture/ws/push", {
    data: {
      type: "approval.create",
      payload: {
        approval_id: "call-approval",
        tool: "write_file",
        summary: "Write the build report",
        arguments: "{}",
        expires_at: Date.now() + 60000,
      },
    },
  })
  const approval = page.locator("section", {
    hasText: "write_file needs approval",
  })
  await expect(approval).toBeVisible()
  await approval.getByRole("button", { name: "Approve", exact: true }).click()
  await panel.getByRole("button", { name: "Stop task", exact: true }).click()
  const confirmation = page.getByRole("alertdialog")
  await expect(confirmation).toBeVisible()
  await confirmation
    .getByRole("button", { name: "Stop task", exact: true })
    .click()
  await expect(panel.getByRole("list")).toContainText("Stopped")
  await panel.getByRole("button", { name: "End call", exact: true }).click()
  await expect(panel).toBeHidden()
  await expect(page.getByText("Call · 0:12", { exact: true })).toBeVisible()
  const received = await (await request.get("/__fixture/call/received")).json()
  expect(
    received.some((frame: { type: string }) => frame.type === "call.start"),
  ).toBe(true)
  expect(
    received.filter(
      (frame: { type: string }) => frame.type === "call.stop_task",
    ),
  ).toHaveLength(1)
  expect(
    received.some((frame: { type: string }) => frame.type === "call.end"),
  ).toBe(true)
  await page.getByRole("button", { name: "Call", exact: true }).click()
  await expect(panel).toBeVisible()
  await panel.getByRole("button", { name: /^Mute/ }).click()
  await expect(panel.getByRole("button", { name: /^Unmute/ })).toHaveAttribute(
    "aria-pressed",
    "true",
  )
  await request.post("/__fixture/call/push", {
    data: {
      type: "call.ended",
      payload: {
        reason: "network",
        error_code: "network",
        message: "connection lost",
        duration_s: 2,
        usage_s: 0,
        confirmed: false,
        fallback: "hands_free",
      },
    },
  })
  await expect(panel).toBeHidden()
  await expect(page.getByRole("alert")).toContainText(
    "microphone remains muted",
  )
  await expect(
    page.getByRole("button", { name: "Unmute and start hands-free" }),
  ).toBeVisible()
  await page.screenshot({
    path: info.outputPath("call-failure-dark.png"),
    fullPage: true,
    animations: "disabled",
  })
})
