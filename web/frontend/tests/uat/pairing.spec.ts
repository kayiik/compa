import { execFile } from "node:child_process"
import path from "node:path"
import { promisify } from "node:util"

import { expect, test } from "@playwright/test"

import { authenticate } from "./helpers"

const password = process.env.COMPA_UAT_PASSWORD
const channelDriver = process.env.COMPA_UAT_CHANNEL_DRIVER
const workspace = process.env.COMPA_UAT_WORKSPACE
if (!password || !channelDriver || !workspace)
  throw new Error("UAT environment is incomplete")
const execute = promisify(execFile)

async function sendFakeSender(sender = "UAT_OWNER") {
  const { stdout } = await execute(
    channelDriver!,
    ["-home", path.dirname(workspace!), "-sender", sender],
    { timeout: 10_000, maxBuffer: 16384 },
  )
  return JSON.parse(stdout) as {
    admitted: boolean
    owner: boolean
    pending: boolean
  }
}

test("owner approves a held fake sender and strangers stay refused", async ({
  page,
}) => {
  await authenticate(page, password!)
  expect(await sendFakeSender()).toEqual({
    admitted: false,
    owner: false,
    pending: true,
  })
  await page.goto("/channels/slack")
  const sender = page.getByRole("listitem").filter({ hasText: "UAT Owner" })
  await expect(sender).toContainText("slack:UAT_OWNER")
  await sender.getByRole("button", { name: "Approve", exact: true }).click()
  await expect(page.getByText("Pairing Requests", { exact: true })).toHaveCount(
    0,
  )
  const config = await (
    await page.request.get("/api/channels/slack/config")
  ).json()
  expect(config.config.enabled).toBe(false)
  expect(config.config.allow_from).toEqual(["slack:UAT_OWNER"])
  expect(await sendFakeSender()).toEqual({
    admitted: true,
    owner: true,
    pending: false,
  })
  expect(await sendFakeSender("UAT_STRANGER")).toEqual({
    admitted: false,
    owner: false,
    pending: false,
  })
  await page.reload()
  await expect(page.getByText("Pairing Requests", { exact: true })).toHaveCount(
    0,
  )
})
