import { createFileRoute } from "@tanstack/react-router"

import { M4SuperpowersPage } from "@/components/m4-superpowers-page"

export const Route = createFileRoute("/m4")({
  component: M4SuperpowersPage,
})
