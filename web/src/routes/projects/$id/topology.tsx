import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Share2GlassIcon } from '@thesvg/ui-react'
import {
  projectTopologyQueryOptions,
  useLiveProjectTopology,
} from '../../../queries/projectTopology'
import {
  projectDetailQueryOptions,
  useProject,
} from '../../../queries/projects'
import { InfraCanvas } from '../../../components/topology/InfraCanvas'
import { CanvasMobileList } from '../../../components/canvas/CanvasMobileList'
import { ViewModeSwitch } from '../../../components/viewMode/ViewModeSwitch'
import { useViewMode } from '../../../hooks/useViewMode'
import { parseViewMode, VIEW_PARAM } from '../../../lib/viewMode'
import { Breadcrumbs } from '../../../components/Breadcrumbs'
import { routeErrorMessage } from '../../../lib/apiError'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { PageTemplate } from '@/components/shell/PageTemplate'

// Interactive canvas over GET /api/v1/projects/{id}/topology. Same
// standalone-route shape $id/environments/$envId.tsx uses.
export const Route = createFileRoute('/projects/$id/topology')({
  validateSearch: (search: Record<string, unknown>): { view?: string } => {
    const view = parseViewMode(search[VIEW_PARAM])
    return view ? { view } : {}
  },
  loader: ({ context: { queryClient }, params: { id } }) =>
    Promise.all([
      queryClient.ensureQueryData(projectDetailQueryOptions(id)),
      queryClient.ensureQueryData(projectTopologyQueryOptions(id)),
    ]),
  component: ProjectTopologyPage,
  pendingComponent: ProjectTopologyPending,
  errorComponent: ProjectTopologyError,
})

function ProjectTopologyPage() {
  const { id } = Route.useParams()
  const { t } = useTranslation('infraCanvas')
  const { data: project } = useProject(id)
  const { data: graph } = useLiveProjectTopology(id)
  const empty = graph.nodes.length === 0
  const view = useViewMode('infra')
  const title = t('title', { name: project.name })
  const description = t('description')
  const emptyTitle = t('empty.title')
  const emptyDescription = t('empty.description')

  return (
    <PageTemplate
      breadcrumb={<Breadcrumbs projectId={id} />}
      title={title}
      description={description}
      actions={<ViewModeSwitch surface="infra" />}
    >
      {empty ? (
        <EmptyState
          icon={<Share2GlassIcon className="size-6" />}
          title={emptyTitle}
          description={emptyDescription}
          action={
            <Link
              to="/projects/$id"
              params={{ id }}
              className="text-sm font-medium text-foreground underline underline-offset-4"
            >
              {t('empty.action')}
            </Link>
          }
        />
      ) : view.mode === 'dashboard' ? (
        <CanvasMobileList graph={graph} />
      ) : (
        <InfraCanvas
          projectId={id}
          graph={graph}
          mapMode={view.isMobile ? 'locked' : 'edit'}
          mapReadOnly={view.isMobile}
        />
      )}
    </PageTemplate>
  )
}

function ProjectTopologyPending() {
  return (
    <div className="space-y-4" aria-hidden="true">
      <div>
        <Skeleton className="h-6 w-56" />
        <Skeleton className="mt-1 h-4 w-96" />
      </div>
      <Skeleton className="h-[28rem] w-full rounded-xl" />
    </div>
  )
}

function ProjectTopologyError({ error }: { error: unknown }) {
  const { t } = useTranslation('infraCanvas')
  return (
    <Alert variant="destructive">
      <AlertDescription>
        <p className="font-medium">{t('error.title')}</p>
        <p>{routeErrorMessage(error)}</p>
      </AlertDescription>
    </Alert>
  )
}
