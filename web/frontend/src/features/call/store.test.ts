import { describe, expect, it } from "vitest"

import { decodePCM, parseCallEvent } from "./protocol"
import { initialCall, reduceCall } from "./store"

describe("call protocol and task state", () => {
  it("rejects malformed protocol/audio while ignoring additive unknown events", () => {
    expect(() =>
      parseCallEvent(
        JSON.stringify({ type: "call.usage", payload: { seconds: -1 } }),
        "a",
      ),
    ).toThrow()
    expect(() => decodePCM(new ArrayBuffer(3))).toThrow()
    expect(
      parseCallEvent(JSON.stringify({ type: "future.event" }), "a"),
    ).toBeNull()
  })
  it("retains the current task revision and keeps token snapshots separate", () => {
    let state = initialCall("a")
    state = reduceCall(
      state,
      {
        type: "call.task",
        payload: {
          task_id: "t1",
          revision: 2,
          request: "Thursday",
          status: "steered",
        },
      },
      0,
    )
    state = reduceCall(
      state,
      {
        type: "call.task",
        payload: {
          task_id: "t1",
          revision: 1,
          request: "Friday",
          status: "done",
        },
      },
      0,
    )
    expect(state.tasks[0]).toMatchObject({
      revision: 2,
      request: "Thursday",
      status: "steered",
    })
    state = reduceCall(
      state,
      {
        type: "call.usage",
        payload: {
          tokens: { prompt_tokens: 8, response_tokens: 2, total_tokens: 10 },
        },
      },
      0,
    )
    expect(state.usageSeconds).toBe(0)
    expect(state.tokens?.total_tokens).toBe(10)
  })
})
