import { expect, test } from "@playwright/test"

// The chat prompts: the fixture server pushes approval.create and
// question.create over the chat socket, and the UI answers them.
async function sockets(request: {
  get: (url: string) => Promise<{ json: () => Promise<unknown> }>
}) {
  return (await (await request.get("/__fixture/ws/sockets")).json()) as Array<{
    session: string
  }>
}

async function push(
  request: {
    post: (
      url: string,
      options: { data: unknown },
    ) => Promise<{ json: () => Promise<unknown> }>
  },
  type: string,
  payload: Record<string, unknown>,
) {
  const response = await request.post("/__fixture/ws/push", {
    data: { type, payload },
  })
  return (await response.json()) as { sent: number }
}

async function received(request: {
  get: (url: string) => Promise<{ json: () => Promise<unknown> }>
}) {
  return (await (await request.get("/__fixture/ws/received")).json()) as Array<{
    session: string
    message: Record<string, unknown>
  }>
}

test.beforeEach(async ({ request }) => {
  await request.post("/__fixture/reset")
})

test("approval and question cards answer through the socket", async ({
  page,
  request,
}) => {
  // The chat opens its socket only while the gateway runs.
  await request.post("/api/gateway/start")
  // No tour overlay: it would cover the cards.
  await page.addInitScript(() => {
    localStorage.setItem(
      "compa-tour-state",
      JSON.stringify({ currentStep: "completed", isActive: false }),
    )
  })
  await page.goto("/")
  // The chat opens its socket on load.
  await expect
    .poll(async () => (await sockets(request)).length, { timeout: 30_000 })
    .toBeGreaterThan(0)

  // An approval the agent asks about shows as a card, not text.
  const approval = await push(request, "approval.create", {
    approval_id: "e2e-approval-1",
    tool: "exec",
    summary: "rm -rf /",
    arguments: '{"action":"run","command":"rm -rf /"}',
    expires_at: Date.now() + 60_000,
  })
  expect(approval.sent).toBeGreaterThan(0)
  const approvalCard = page.locator("section", {
    hasText: "exec needs approval",
  })
  await expect(approvalCard).toBeVisible()
  await expect(
    approvalCard.getByText("rm -rf /", { exact: true }),
  ).toBeVisible()
  await approvalCard
    .getByRole("button", { name: "Approve", exact: true })
    .click()

  // A question shows its options; answering sends one answer in order.
  const question = await push(request, "question.create", {
    question_id: "e2e-question-1",
    questions: [
      {
        header: "Color",
        question: "Which color?",
        options: [
          { label: "Red", description: "Warm" },
          { label: "Blue", description: "Calm" },
        ],
      },
    ],
    expires_at: Date.now() + 60_000,
  })
  expect(question.sent).toBeGreaterThan(0)
  const questionCard = page.locator("section", { hasText: "Which color?" })
  await expect(questionCard).toBeVisible()
  await questionCard.locator("label", { hasText: "Blue" }).click()
  await questionCard.getByRole("button", { name: "Submit" }).click()

  // Both answers reach the server as frames. The inspection endpoint drains
  // what it returns, so collect across polls instead of reading twice.
  const seen: Array<{
    session: string
    message: Record<string, unknown>
  }> = []
  await expect
    .poll(
      async () => {
        const frames = await received(request)
        seen.push(...frames)
        return seen.filter(
          (entry) =>
            (entry.message as { type?: string }).type === "approval.answer" ||
            (entry.message as { type?: string }).type === "question.answer",
        ).length
      },
      { timeout: 15_000 },
    )
    .toBe(2)
  const frames = seen
  const approvalAnswer = frames.find(
    (entry) => (entry.message as { type?: string }).type === "approval.answer",
  )?.message as { payload?: Record<string, unknown> }
  expect(approvalAnswer?.payload?.approval_id).toBe("e2e-approval-1")
  expect(approvalAnswer?.payload?.approve).toBe(true)
  const questionAnswer = frames.find(
    (entry) => (entry.message as { type?: string }).type === "question.answer",
  )?.message as { payload?: Record<string, unknown> }
  expect(questionAnswer?.payload?.question_id).toBe("e2e-question-1")
  expect(questionAnswer?.payload?.answers).toEqual([
    { selected: ["Blue"], text: "" },
  ])
})
