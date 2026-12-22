import { createFileRoute } from '@tanstack/react-router'
import { FleetMap, type FleetView } from '../components/fleetMap/FleetMap'

export const Route = createFileRoute('/map')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { project?: string; view?: FleetView } => ({
    ...(typeof search.project === 'string' && search.project
      ? { project: search.project }
      : {}),
    ...(search.view === 'leadership' ? { view: 'leadership' } : {}),
  }),
  component: FleetMapRoute,
})

function FleetMapRoute() {
  const { project, view } = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <FleetMap
      project={project ?? null}
      view={view ?? 'map'}
      onViewChange={(next) =>
        void navigate({
          search: (prev) => ({
            ...prev,
            view: next === 'leadership' ? next : undefined,
          }),
          replace: true,
        })
      }
      onProjectChange={(next) =>
        void navigate({
          search: (prev) => ({ ...prev, project: next ?? undefined }),
          replace: true,
        })
      }
    />
  )
}

// ref: 0e9e02570e60
