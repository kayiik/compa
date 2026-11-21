import { expect, test } from "@playwright/test"

import { authenticate } from "./helpers"

const password = process.env.COMPA_UAT_PASSWORD
const moduleProgram = process.env.COMPA_UAT_MODULE_PROGRAM
if (!password || !moduleProgram)
  throw new Error("UAT environment is incomplete")

test("public fake module installs, invokes, disables and removes through the UI", async ({
  page,
}) => {
  await authenticate(page, password!)
  await page.goto("/agent/modules")
  await page
    .getByRole("textbox", { name: "Path to a module executable" })
    .fill(moduleProgram!)
  const installing = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === "/api/modules/install" &&
      response.request().method() === "POST",
    { timeout: 30_000 },
  )
  await page.getByRole("button", { name: "Install", exact: true }).click()
  const installed = await installing
  expect(installed.ok(), await installed.text()).toBe(true)
  expect((await installed.json()).module).toBe("fake")
  await expect(
    page.getByRole("heading", { name: "fake", exact: true }),
  ).toBeVisible()
  await page.getByRole("button", { name: /^fake\.echo\b/ }).click()
  await page
    .getByRole("textbox", { name: "fake.echo", exact: true })
    .fill(JSON.stringify({ name: "UAT_MODULE_CONTENT", repeat: 2 }))
  const invoking = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === "/api/modules/fake/invoke" &&
      response.request().method() === "POST",
    { timeout: 30_000 },
  )
  await page.getByRole("button", { name: "Run", exact: true }).click()
  const invocation = await invoking
  expect(invocation.ok(), await invocation.text()).toBe(true)
  const result = await invocation.json()
  expect(result.ok).toBe(true)
  expect(result.result).toEqual({
    echoed: "UAT_MODULE_CONTENTUAT_MODULE_CONTENT",
    count: 2,
  })
  expect(result.execution).toMatchObject({
    local: true,
    network: false,
    external_writes: false,
    estimated_cost: 0,
    actual_cost: 0,
  })
  await page
    .locator("summary")
    .filter({ hasText: /^result$/ })
    .click()
  await expect(
    page
      .locator("pre")
      .filter({ hasText: "UAT_MODULE_CONTENTUAT_MODULE_CONTENT" }),
  ).toBeVisible()
  await page.getByRole("button", { name: "Disable", exact: true }).click()
  await expect(page.getByText(/^Disabled — these capabilities/)).toBeVisible()
  const refused = await page.request.post("/api/modules/fake/invoke", {
    data: { capability: "fake.echo", input: { name: "MUST_NOT_RUN" } },
  })
  expect(refused.status()).toBe(409)
  expect(await refused.text()).toContain("disabled")
  await page.getByRole("button", { name: "Enable", exact: true }).click()
  await expect(
    page.getByRole("button", { name: "Disable", exact: true }),
  ).toBeVisible()
  await page.getByRole("button", { name: "Remove", exact: true }).click()
  const removing = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === "/api/modules/fake" &&
      response.request().method() === "DELETE",
    { timeout: 30_000 },
  )
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "Remove module", exact: true })
    .click()
  const removed = await removing
  expect(removed.status()).toBe(200)
  await expect(
    page.getByRole("heading", { name: "fake", exact: true }),
  ).toHaveCount(0)
  await expect
    .poll(async () => {
      const remaining = await (await page.request.get("/api/modules")).json()
      return remaining.some(
        (module: { module?: string }) => module.module === "fake",
      )
    })
    .toBe(false)
})
