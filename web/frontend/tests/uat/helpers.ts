import { type Page, expect } from "@playwright/test"

/**
 * Signs in and waits for the gateway. On a fresh first run it sets the
 * password, which signs in at once: there is no second password prompt.
 */
export async function authenticate(page: Page, password: string) {
  await page.addInitScript(() => {
    localStorage.setItem(
      "compa-tour-state",
      JSON.stringify({ currentStep: "completed", isActive: false }),
    )
  })
  await page.goto("/")
  await expect(page).toHaveURL(/\/(launcher-setup|launcher-login)$/)
  // Both first-run pages show the product.
  await expect(page.getByText("Compa", { exact: true })).toBeVisible()
  const submitted = page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      /^\/api\/auth\/(login|setup)$/.test(new URL(response.url()).pathname),
    { timeout: 30_000 },
  )
  if (page.url().endsWith("/launcher-setup")) {
    await page.locator("#setup-password").fill(password)
    await page.locator("#setup-confirm").fill(password)
    await page.getByRole("button", { name: /set password/i }).click()
  } else {
    await page.locator("#launcher-password").fill(password)
    await page.getByRole("button", { name: /sign in/i }).click()
  }
  // Password verification may still be in flight after the click. Assert its
  // result before waiting for navigation rather than spending a 5s URL timeout
  // on the server's password work (or hiding an actual failed sign-in).
  expect((await submitted).status()).toBe(200)
  await expect(page).toHaveURL(/\/$/, { timeout: 15_000 })
  await expect
    .poll(
      async () => {
        const response = await page.request.get("/api/gateway/status")
        return (await response.json()).gateway_status
      },
      { timeout: 30_000 },
    )
    .toBe("running")
}
