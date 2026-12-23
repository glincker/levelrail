import { Navigate, createFileRoute } from '@tanstack/react-router'
import { CanvasDashboards } from '@/components/dashboard/CanvasDashboards'
import { useShellMode } from '@/hooks/useViewMode'

// Classic keeps boards on the home Dashboard, old links redirect there. Canvas
// has no home Dashboard, so it shows the boards on this page.
export const Route = createFileRoute('/dashboards')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { id?: string; board?: string } => ({
    ...(typeof search.id === 'string' && search.id ? { id: search.id } : {}),
    ...(typeof search.board === 'string' && search.board
      ? { board: search.board }
      : {}),
  }),
  component: DashboardsPage,
})

function DashboardsPage() {
  const { mode } = useShellMode()
  const search = Route.useSearch()
  const board = search.board ?? search.id
  if (mode === 'canvas') return <CanvasDashboards board={board} />
  return <Navigate to="/" search={board ? { board } : {}} replace />
}
