import { fireEvent, render, screen } from "@testing-library/react"
import { Provider } from "jotai"
import { beforeEach, describe, expect, it, vi } from "vitest"

import "@/i18n"

import { TourGuide } from "./tour-guide"

const navigate = vi.hoisted(() => vi.fn())

vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => navigate,
}))

const renderTour = () =>
  render(
    <Provider>
      <TourGuide />
    </Provider>,
  )

beforeEach(() => {
  localStorage.clear()
  navigate.mockClear()
})

describe("TourGuide", () => {
  it("opens Models when the last card is finished", () => {
    renderTour()
    fireEvent.click(screen.getByRole("button", { name: "Next" }))
    fireEvent.click(screen.getByRole("button", { name: "Set up models" }))
    expect(navigate).toHaveBeenCalledWith({ to: "/models" })
    expect(screen.queryByText("Pick your models")).toBeNull()
  })

  it("stays on the page when the tour is skipped", () => {
    renderTour()
    fireEvent.click(screen.getByRole("button", { name: "Skip tour" }))
    expect(navigate).not.toHaveBeenCalled()
    expect(screen.queryByText("Welcome to Compa")).toBeNull()
  })
})
