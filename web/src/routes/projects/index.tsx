import {
  createFileRoute,
  useRouter,
  type ErrorComponentProps,
} from '@tanstack/react-router'
import { Suspense, lazy } from 'react'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { projectListQueryOptions } from '../../queries/projects'
import { useTranslation } from 'react-i18next'
import { PageTemplate } from '../../components/shell/PageTemplate'
import { EmptyState } from '../../components/ui/empty-state'
import { Button } from '../../components/ui/button'
import { Card } from '../../components/ui/card'
import { DefaultEnvBackfill } from '../../components/projects/DefaultEnvBackfill'

const ProjectWall = lazy(
  () => import('../../components/projectWall/ProjectWall'),
)

// Loader primes the Query cache; the board reads it via useProjects().
export const Route = createFileRoute('/projects/')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(projectListQueryOptions()),
  validateSearch: (s: Record<string, unknown>): { group?: string } =>
    typeof s.group === 'string' && s.group ? { group: s.group } : {},
  component: ProjectListPage,
  pendingComponent: ProjectListPending,
  errorComponent: ProjectListError,
})

function ProjectListPage() {
  return (
    <Suspense fallback={<ProjectListPending />}>
      <div className="space-y-4">
        <DefaultEnvBackfill />
        <ProjectWall />
      </div>
    </Suspense>
  )
}

function ProjectListError({ error, reset }: ErrorComponentProps) {
  const { t } = useTranslation('common')
  const router = useRouter()
  return (
    <PageTemplate title={t('banners.projects.title')}>
      <EmptyState
        kind="error"
        icon={<TriangleAlertGlassIcon className="size-5" />}
        title={t('projectsPage.error.title')}
        description={t('projectsPage.error.description', {
          error: error instanceof Error ? error.message : '',
        })}
        action={
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              reset()
              void router.invalidate()
            }}
          >
            {t('projectsPage.error.retry')}
          </Button>
        }
      />
    </PageTemplate>
  )
}

function ProjectListPending() {
  const { t } = useTranslation('common')
  return (
    <PageTemplate title={t('banners.projects.title')}>
      <div className="@container">
        <div className="grid gap-3 @xl:grid-cols-2 @4xl:grid-cols-3">
          {Array.from({ length: 3 }, (_, i) => (
            <Card
              key={i}
              aria-hidden="true"
              className="h-56 animate-pulse bg-muted/40 motion-reduce:animate-none"
            />
          ))}
        </div>
      </div>
    </PageTemplate>
  )
}
