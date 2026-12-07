import { render, screen } from "@testing-library/react"
import type { ReactNode } from "react"
import { describe, expect, it, vi } from "vitest"

import "@/i18n"

import { AppLayout } from "./app-layout"

vi.mock("sonner", () => ({
  Toaster: () => null,
}))
vi.mock("@/components/app-header", () => ({
  AppHeader: () => <header aria-label="Application header" />,
}))
vi.mock("@/components/app-sidebar", () => ({
  AppSidebar: () => <nav aria-label="Icon rail" />,
}))
vi.mock("@/components/compitas/compita-dock", () => ({
  CompitaDock: () => null,
}))
vi.mock("@/components/tour/tour-guide", () => ({
  TourGuide: () => null,
}))

vi.mock("@/components/ui/sidebar", () => ({
  SidebarProvider: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
}))
vi.mock("@/components/ui/tooltip", () => ({
  TooltipProvider: ({ children }: { children: ReactNode }) => <>{children}</>,
}))
vi.mock("@/components/m3-workspace-roster", () => ({
  M3WorkspaceRoster: () => (
    <aside aria-label="Workspace roster">Workspace roster</aside>
  ),
}))
vi.mock("@/components/m3-computer-inspector", () => ({
  M3ComputerInspector: () => (
    <aside aria-label="Computer inspector">Computer inspector</aside>
  ),
}))

describe("M3 app shell", () => {
  it("renders the icon rail, workspace roster, main thread, and computer inspector", () => {
    render(
      <AppLayout>
        <div>Main thread</div>
      </AppLayout>,
    )

    expect(
      screen.getByRole("navigation", { name: "Icon rail" }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole("complementary", { name: "Workspace roster" }),
    ).toBeInTheDocument()
    expect(screen.getByRole("main")).toHaveTextContent("Main thread")
    expect(
      screen.getByRole("complementary", { name: "Computer inspector" }),
    ).toBeInTheDocument()
  })
})
