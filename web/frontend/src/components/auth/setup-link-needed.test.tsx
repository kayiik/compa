import { render, screen } from "@testing-library/react"
import type { ReactNode } from "react"
import { describe, expect, it, vi } from "vitest"

import "@/i18n"

import { SetupLinkNeeded } from "./setup-link-needed"

vi.mock("@/components/auth/auth-shell", () => ({
  AuthShell: (props: {
    title: string
    description: string
    children: ReactNode
  }) => (
    <main>
      <h1>{props.title}</h1>
      <p>{props.description}</p>
      {props.children}
    </main>
  ),
}))

describe("SetupLinkNeeded", () => {
  it("says where the setup link comes from and offers sign-in", () => {
    render(<SetupLinkNeeded />)
    expect(
      screen.getByRole("heading", { name: "Open Compa's setup link" }),
    ).toBeInTheDocument()
    expect(screen.getByText(/one-time link/)).toBeInTheDocument()
    expect(screen.getByText(/Open Console/)).toBeInTheDocument()
    expect(screen.getByText(/setup link Compa printed/)).toBeInTheDocument()
    expect(
      screen.getByRole("link", { name: "Already have a password? Sign in" }),
    ).toHaveAttribute("href", "/launcher-login")
    expect(document.querySelector("input")).toBeNull()
  })
})
