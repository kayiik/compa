import fs from "node:fs/promises"
import path from "node:path"

import { expect, test } from "@playwright/test"

import { authenticate } from "./helpers"

const password = process.env.COMPA_UAT_PASSWORD
const fakeURL = process.env.COMPA_UAT_FAKE_URL
const workspace = process.env.COMPA_UAT_WORKSPACE
if (!password || !fakeURL || !workspace)
  throw new Error("UAT environment is incomplete")

test("skill installation uses only the local registry and saves its real archive", async ({
  page,
  request,
}) => {
  await request.post(`${fakeURL}/__uat/reset`)
  await authenticate(page, password!)
  await page.goto("/agent/hub")
  await page
    .getByPlaceholder(
      "Search for capabilities like github, docker, database...",
    )
    .fill("uat-local-skill")
  await page.getByRole("button", { name: "Search", exact: true }).click()
  await expect(page.getByText("UAT Local Skill", { exact: true })).toBeVisible()
  const installed = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === "/api/skills/install" &&
      response.request().method() === "POST",
    { timeout: 30_000 },
  )
  await page.getByRole("button", { name: "Install", exact: true }).click()
  const response = await installed
  expect(response.ok(), await response.text()).toBe(true)
  const result = await response.json()
  expect(result.registry).toBe("clawhub")
  expect(result.version).toBe("1.0.0")
  await expect(
    page.getByRole("button", { name: "Installed", exact: true }),
  ).toBeVisible()
  const content = await fs.readFile(
    path.join(workspace!, "skills", "uat-local-skill", "SKILL.md"),
    "utf8",
  )
  expect(content).toContain("UAT_SKILL_CONTENT")
  const detail = await (
    await page.request.get("/api/skills/uat-local-skill")
  ).json()
  expect(detail.source).toBe("workspace")
  expect(detail.registry_name).toBe("clawhub")
  expect(detail.installed_version).toBe("1.0.0")
  expect(detail.content).toContain("UAT_SKILL_CONTENT")
  const observed = await (await request.get(`${fakeURL}/__uat/requests`)).json()
  expect(observed.registry).toEqual(
    expect.arrayContaining([
      "/api/v1/search",
      "/api/v1/skills/uat-local-skill",
      "/api/v1/download",
    ]),
  )
})

test("hardware guidance is local and opt-in", async ({ page, request }) => {
  await request.post(`${fakeURL}/__uat/reset`)
  await authenticate(page, password!)

  const hardwareDir = path.join(workspace!, "skills", "hardware")
  await expect(fs.access(hardwareDir)).rejects.toThrow()

  const listed = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === "/api/skills/bundled" &&
      response.request().method() === "GET",
    { timeout: 30_000 },
  )
  await page.goto("/agent/hub")
  const listResponse = await listed
  expect(listResponse.ok(), await listResponse.text()).toBe(true)
  expect(await listResponse.json()).toMatchObject({
    skills: [
      {
        name: "hardware",
        installed: false,
      },
    ],
  })

  await expect(
    page.getByRole("heading", { name: "Hardware guidance", exact: true }),
  ).toBeVisible()
  await expect(
    page.getByText(
      "Installs guidance only. I2C, SPI, and serial remain off in Tools; Devices remains off in Settings.",
      { exact: true },
    ),
  ).toBeVisible()

  const installing = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname ===
        "/api/skills/bundled/hardware/install" &&
      response.request().method() === "POST",
    { timeout: 30_000 },
  )
  await page
    .getByRole("button", { name: "Install locally", exact: true })
    .click()
  const installResponse = await installing
  expect(installResponse.ok(), await installResponse.text()).toBe(true)
  expect(await installResponse.json()).toMatchObject({
    status: "ok",
    skill: { name: "hardware" },
  })
  await expect(
    page.getByRole("button", { name: "Installed", exact: true }),
  ).toBeVisible()
  await expect(
    page.getByRole("button", { name: "View Local", exact: true }),
  ).toBeVisible()

  await expect(
    fs.readFile(path.join(hardwareDir, "SKILL.md"), "utf8"),
  ).resolves.toContain("# Hardware (I2C / SPI)")
  const toolsResponse = await page.request.get("/api/tools")
  expect(toolsResponse.ok(), await toolsResponse.text()).toBe(true)
  const tools = (await toolsResponse.json()) as {
    tools: { name: string; status: string }[]
  }
  const toolStatuses = new Map(
    tools.tools.map((tool) => [tool.name, tool.status]),
  )
  for (const name of ["i2c", "spi", "serial"])
    expect(toolStatuses.get(name)).toBe("disabled")

  const observed = await (await request.get(`${fakeURL}/__uat/requests`)).json()
  expect(observed.registry).toEqual([])
})
