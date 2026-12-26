import { lazy, Suspense, useState } from 'react'
import { DemoInstallState } from '@/components/demo/DemoInstallState'
import { isDemoFinalError } from '@/lib/apiError'
import { createFileRoute, useNavigate, useSearch } from '@tanstack/react-router'
import { BinaryTreeGlassIcon } from '@thesvg/ui-react'
import { LoadError } from '@/components/LoadError'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { Button } from '@/components/ui/button'
import { PipelineAttentionStrip } from '../../components/PipelineAttentionStrip'
import { PipelineOIDCCard } from '../../components/PipelineOIDCCard'
import { PipelineOverviewFilters } from '../../components/PipelineOverviewFilters'
import { PipelineOverviewTable } from '../../components/PipelineOverviewTable'
import { PipelineSummaryTiles } from '../../components/PipelineSummaryTiles'
import {
  LoadFailed,
  ScopedPipelines,
} from '../../components/pipelinesPage/ScopedPipelines'
import {
  TemplateCards,
  type TemplatePick,
} from '../../components/pipelinesPage/TemplateCards'
import {
  hasActiveFilters,
  parseOverviewFilters,
} from '../../lib/pipelineOverview'
import { usePipelineRunRows } from '../../queries/pipelineOverview'
import type { PipelineOverviewFilters as Filters } from '../../types/pipelineOverview'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { NativeSelect } from '@/components/ui/native-select'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useIsRoot } from '../../hooks/useIsRoot'
import type {
  PipelineOwner,
  PipelineScopeFilter,
} from '../../lib/pipelineScope'
import { projectListQueryOptions } from '../../queries/projects'

const CreatePipelineDialog = lazy(
  () => import('../../components/pipelinesPage/CreatePipelineDialog'),
)
const ScopedRunSheet = lazy(
  () => import('../../components/pipelinesPage/ScopedRunSheet'),
)

// run (and project for a project pipeline) deep-links one scoped run.
type PipelinesSearch = Filters & {
  run?: string
  project?: string
}

export const Route = createFileRoute('/pipelines/')({
  validateSearch: (search: Record<string, unknown>): PipelinesSearch => ({
    ...parseOverviewFilters(search),
    run: typeof search.run === 'string' ? search.run : undefined,
    project: typeof search.project === 'string' ? search.project : undefined,
  }),
  component: PipelinesPage,
})

function PipelinesPage() {
  const { t } = useTranslation('pipelines')
  const [scope, setScope] = useState<PipelineScopeFilter>('all')
  const [projectId, setProjectId] = useState('')
  const [pick, setPick] = useState<TemplatePick | null>(null)
  const [openRun, setOpenRun] = useState<{
    owner: PipelineOwner
    runId: string
  } | null>(null)
  const isRoot = useIsRoot()
  const linked: PipelinesSearch = useSearch({ strict: false })
  const navigate = useNavigate()
  const shownRun = linked.run
    ? {
        owner: (linked.project
          ? { kind: 'project', id: linked.project }
          : { kind: 'instance' }) satisfies PipelineOwner as PipelineOwner,
        runId: linked.run,
      }
    : openRun
  const showRun = (next: typeof openRun) => {
    setOpenRun(next)
    if (linked.run) {
      void navigate({
        to: '/pipelines',
        search: parseOverviewFilters({ ...linked }),
      })
    }
  }
  const projectList = useQuery(projectListQueryOptions())
  const projects = projectList.data ?? []
  const projectsError = projectList.data ? null : projectList.error
  const project = projects.find((p) => p.id === projectId) ?? projects[0]

  const instanceOwners: PipelineOwner[] = isRoot ? [{ kind: 'instance' }] : []
  const owners: PipelineOwner[] =
    scope === 'instance'
      ? instanceOwners
      : scope === 'project'
        ? project
          ? [{ kind: 'project', id: project.id }]
          : []
        : scope === 'all'
          ? [
              ...instanceOwners,
              ...projects.map((p): PipelineOwner => ({
                kind: 'project',
                id: p.id,
              })),
            ]
          : []
  const showAppRuns = scope === 'all' || scope === 'app'
  const scopes: PipelineScopeFilter[] = isRoot
    ? ['all', 'instance', 'project', 'app']
    : ['all', 'project', 'app']

  return (
    <PageTemplate
      icon={<BinaryTreeGlassIcon size="1.4em" />}
      title={t('page.title')}
      description={t('page.description')}
      width="wide"
    >
      <div className="space-y-5">
        <div className="flex flex-wrap items-center gap-2">
          <SegmentedControl
            aria-label={t('page.scopeLabel')}
            value={scope}
            onValueChange={setScope}
            options={scopes.map((value) => ({
              value,
              label: t(`page.scope.${value}`),
            }))}
          />
          {scope === 'project' && project ? (
            <NativeSelect
              aria-label={t('page.scope.project')}
              value={project.id}
              onChange={(e) => setProjectId(e.target.value)}
            >
              {projects.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </NativeSelect>
          ) : null}
        </div>
        <TemplateCards scope={scope} onPick={setPick} />
        {projectsError && (scope === 'all' || scope === 'project') ? (
          <LoadFailed
            message={projectsError.message}
            onRetry={() => void projectList.refetch()}
          />
        ) : null}
        {owners.length > 0 ? (
          <ScopedPipelines
            owners={owners}
            projects={projects}
            showRuns={scope !== 'all'}
            onOpenRun={(owner, runId) => setOpenRun({ owner, runId })}
          />
        ) : scope === 'project' && !projectsError ? (
          <p className="text-sm text-muted-foreground">
            {t('page.needProject')}
          </p>
        ) : null}
        {showAppRuns ? <AppRuns /> : null}
      </div>
      <Suspense fallback={null}>
        {pick ? (
          <CreatePipelineDialog
            pick={pick}
            projects={projects}
            canInstance={isRoot}
            defaultOwner={
              scope === 'instance' || scope === 'project'
                ? owners[0]
                : undefined
            }
            onClose={() => setPick(null)}
            onRun={(owner, runId) => setOpenRun({ owner, runId })}
          />
        ) : null}
        {shownRun ? (
          <ScopedRunSheet
            key={shownRun.runId}
            owner={shownRun.owner}
            runId={shownRun.runId}
            onClose={() => showRun(null)}
            onRunChange={(runId) => showRun({ ...shownRun, runId })}
          />
        ) : null}
      </Suspense>
    </PageTemplate>
  )
}

function AppRuns() {
  const { t } = useTranslation('pipelines')
  const linked: PipelinesSearch = useSearch({ strict: false })
  const navigate = useNavigate()
  const filters = parseOverviewFilters({ ...linked })
  const setFilters = (next: Filters) => {
    void navigate({
      to: '/pipelines',
      search: parseOverviewFilters({ ...next }),
      replace: true,
    })
  }
  const query = usePipelineRunRows(filters)
  const rows = query.data?.pages.flatMap((p) => p.runs) ?? []
  const filtered = hasActiveFilters(filters)

  if (!query.isLoading && !query.error && rows.length === 0 && !filtered) {
    return (
      <p className="text-sm text-muted-foreground">{t('page.noAppRuns')}</p>
    )
  }
  return (
    <section aria-label={t('page.appRuns')} className="space-y-4">
      <h2 className="text-sm font-semibold text-foreground">
        {t('page.appRuns')}
      </h2>
      <PipelineSummaryTiles />
      <PipelineAttentionStrip />
      <div className="flex flex-wrap items-center gap-2">
        <PipelineOverviewFilters filters={filters} onChange={setFilters} />
        {filtered ? (
          <Button variant="ghost" size="sm" onClick={() => setFilters({})}>
            {t('page.clearFilters')}
          </Button>
        ) : null}
      </div>
      {query.isLoading ? (
        <TableSkeleton columnCount={6} rowCount={6} />
      ) : isDemoFinalError(query.error) ? (
        <DemoInstallState />
      ) : query.error ? (
        <LoadError error={query.error} onRetry={() => void query.refetch()} />
      ) : rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('page.noMatches')}</p>
      ) : (
        <PipelineOverviewTable
          rows={rows}
          hasMore={query.hasNextPage}
          loadingMore={query.isFetchingNextPage}
          onLoadMore={() => void query.fetchNextPage()}
        />
      )}
      <PipelineOIDCCard />
    </section>
  )
}
