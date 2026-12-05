import { fireEvent, render, screen } from "@testing-library/react"
import type { ReactNode } from "react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { SidebarProvider } from "@/components/ui/sidebar"
import "@/i18n"

import { AppSidebar } from "./app-sidebar"

const route = vi.hoisted(() => ({ pathname: "/" }))

vi.mock("@tanstack/react-router", () => ({
  Link: (props: {
    to: string
    children: ReactNode
    "aria-current"?: "page"
  }) => (
    <a href={props.to} aria-current={props["aria-current"]}>
      {props.children}
    </a>
  ),
  useRouterState: (options: {
    select: (state: { location: { pathname: string } }) => string
  }) => options.select({ location: { pathname: route.pathname } }),
}))

const renderSidebar = () =>
  render(
    <SidebarProvider>
      <AppSidebar />
    </SidebarProvider>,
  )

const link = (name: string) => screen.queryByRole("link", { name })
const advanced = () => screen.getByRole("button", { name: "Advanced" })

beforeEach(() => {
  localStorage.clear()
  route.pathname = "/"
})

describe("AppSidebar", () => {
  it("links to the guide from the bottom of the sidebar", () => {
    renderSidebar()
    const help = screen.getByRole("link", { name: "Help" })
    expect(help).toHaveAttribute(
      "href",
      "https://github.com/kayiik/compa/blob/main/docs/use.md",
    )
    expect(help).toHaveAttribute("target", "_blank")
  })

  it("shows the everyday pages and keeps the rest under Advanced", () => {
    renderSidebar()
    for (const name of ["Chat", "Models", "Channels", "Voice", "Settings"]) {
      expect(link(name)).toBeInTheDocument()
    }
    expect(advanced()).toHaveAttribute("aria-expanded", "false")
    expect(link("Modules")).toBeNull()
    expect(link("Logs")).toBeNull()
  })

  it("opens Advanced on request and remembers it", () => {
    renderSidebar()
    fireEvent.click(advanced())
    for (const name of [
      "Compitas",
      "Skill hub",
      "Skills",
      "Modules",
      "Tools",
      "Logs",
    ]) {
      expect(link(name)).toBeInTheDocument()
    }
    expect(link("Modules")).toHaveAttribute("href", "/agent/modules")
    expect(localStorage.getItem("compa-sidebar-advanced")).toBe("open")
  })

  it("starts open when it was left open", () => {
    localStorage.setItem("compa-sidebar-advanced", "open")
    renderSidebar()
    expect(advanced()).toHaveAttribute("aria-expanded", "true")
    expect(link("Tools")).toBeInTheDocument()
  })

  it("opens by itself on a page that lives under Advanced", () => {
    route.pathname = "/agent/tools"
    renderSidebar()
    expect(link("Tools")).toHaveAttribute("aria-current", "page")
  })
})
