import type { ReactNode } from "react"
import { Toaster } from "sonner"

import { AppHeader } from "@/components/app-header"
import { AppSidebar } from "@/components/app-sidebar"
import { CompitaDock } from "@/components/compitas/compita-dock"
import { M3ComputerInspector } from "@/components/m3-computer-inspector"
import { M3WorkspaceRoster } from "@/components/m3-workspace-roster"
import { TourGuide } from "@/components/tour/tour-guide"
import { SidebarProvider } from "@/components/ui/sidebar"
import { TooltipProvider } from "@/components/ui/tooltip"

export function AppLayout({ children }: { children: ReactNode }) {
  return (
    <TooltipProvider>
      <SidebarProvider
        defaultOpen={false}
        className="flex h-dvh flex-col overflow-hidden"
      >
        <AppHeader />

        <div className="flex flex-1 overflow-hidden">
          <AppSidebar collapsible="icon" />
          <M3WorkspaceRoster />
          <div className="flex w-full flex-col overflow-hidden">
            <main className="flex min-h-0 w-full max-w-full flex-1 flex-col overflow-hidden">
              {children}
            </main>
          </div>
          <M3ComputerInspector />
        </div>
        <Toaster position="bottom-center" />
        <CompitaDock />
        <TourGuide />
      </SidebarProvider>
    </TooltipProvider>
  )
}
