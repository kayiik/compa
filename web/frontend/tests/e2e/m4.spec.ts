import { type Page, expect, test } from "@playwright/test"

test.beforeEach(async ({ page, request }) => {
  await request.post("/__fixture/reset")
  await page.addInitScript(() => {
    localStorage.setItem(
      "compa-tour-state",
      JSON.stringify({ currentStep: "completed", isActive: false }),
    )
  })
})

const expectNoHorizontalScroll = async (page: Page) =>
  expect
    .poll(() =>
      page.evaluate(
        () =>
          document.documentElement.scrollWidth <=
          document.documentElement.clientWidth,
      ),
    )
    .toBe(true)

test("M4 superpowers shell is responsive and complete", async ({
  page,
}) => {
  await page.goto("/m4")
  await expect(page.getByRole("heading", { name: "Superpowers" })).toBeVisible()
  await expect(page.getByRole("tab", { name: "Rooms" })).toBeVisible()
  await expect(page.getByRole("tab", { name: "Templates" })).toBeVisible()
  await expect(page.getByRole("tab", { name: "Playbooks" })).toBeVisible()
  await expect(page.getByRole("tab", { name: "Connectors" })).toBeVisible()
  await expect(page.getByRole("tab", { name: "Onboarding" })).toBeVisible()

  await page.getByRole("tab", { name: "Templates" }).click()
  await expect(page.getByText("Morning Brief")).toBeVisible()
  await expect(page.getByText("PR Triage")).toBeVisible()

  await page.getByRole("tab", { name: "Onboarding" }).click()
  await expect(page.getByText("Ollama")).toBeVisible()
  await expect(page.getByText("Pollinations")).toBeVisible()

  await expectNoHorizontalScroll(page)
})
