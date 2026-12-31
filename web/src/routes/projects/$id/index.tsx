import { ProjectTabPanel } from '../../../components/projectTabs/ProjectTabPanel'
import { projectPanelTab } from '../../../components/projectTabs/projectTabs'
import { parseMapParam } from '../../../hooks/useMapMode'
import { lazy, Suspense, useEffect } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useTranslation } from 'react-i18next'
import { createFileRoute, Link } from '@tanstack/react-router'
import {
  DatabaseGlassIcon,
  FolderGlassIcon,
  PackageGlassIcon,
  Share2GlassIcon,
} from '@thesvg/ui-react'
import {
  projectDetailQueryOptions,
  useProject,
} from '../../../queries/projects'
import { appListQueryOptions } from '../../../queries/apps'
import { databaseListQueryOptions } from '../../../queries/databases'
import { projectTopologyQueryOptions } from '../../../queries/projectTopology'
import { useProjectModel } from '../../../queries/projectModel'
import { environmentListQueryOptions } from '../../../queries/environments'
import { projectEnvQueryOptions } from '../../../queries/projectEnv'
import { useOrganizationListOptional } from '../../../queries/organizations'
import {
  AppRow,
  RowSkeleton as AppRowSkeleton,
} from '../../../components/AppRow'
import {
  DatabaseRow,
  RowSkeleton as DatabaseRowSkeleton,
} from '../../../components/DatabaseRow'
import { Breadcrumbs } from '../../../components/Breadcrumbs'
import { ArtifactRetentionCard } from '../../../components/projects/ArtifactRetentionCard'
import { ImageSigningCard } from '../../../components/projects/ImageSigningCard'
import { ScanPolicyCard } from '../../../components/projects/ScanPolicyCard'
import { ProjectActivity } from '../../../components/projects/ProjectActivity'
import { RestorePointsCard } from '../../../components/projects/RestorePointsCard'
import { RecoveryDrillCard } from '../../../components/projects/drill/RecoveryDrillCard'
import { MoveToOrganizationDialog } from '../../../components/MoveToOrganizationDialog'
import { PendingDraftChip } from '../../../components/canvas/PendingDraftChip'
import { CanvasLink } from '../../../components/canvas/CanvasLink'
import { ProjectViewActions } from '../../../components/viewMode/ProjectViewActions'
import { ViewModeSwitch } from '../../../components/viewMode/ViewModeSwitch'
import { useShellMode, useViewMode } from '../../../hooks/useViewMode'
import { pickStringSearch } from '../../../lib/urlDialog'
import { parseViewMode, VIEW_PARAM } from '../../../lib/viewMode'
import {
  dashboardPathFor,
  normalizeViewContext,
  parseNode,
  rowAnchorId,
} from '../../../lib/viewContext'
import { RiskyApprovalsSwitch } from '../../../components/projects/riskyapprovals/RiskyApprovalsSwitch'
import { QuotaCard } from '../../../components/teams/QuotaCard'
import { ProjectSpendCard } from '../../../components/spend/ProjectSpendCard'
import { ProjectEnvironmentsPanel } from '../../../components/ProjectEnvironmentsPanel'
import {
  LENS_PARAM,
  parseLens,
  type CanvasZonesView,
} from '../../../components/canvas/zones/useCanvasZonesView'
import { useCanvasImmersive } from '../../../components/canvasShell/useCanvasImmersive'
import { ProjectServicesPanel } from '../../../components/projects/ProjectServicesPanel'
import { ExternalAppsCard } from '../../../components/externalApps/ExternalAppsCard'
import { useExternalApps } from '../../../queries/externalApps'
import { ProjectEnvEditor } from '../../../components/ProjectEnvEditor'
import { SharedEnvSecretsCard } from '../../../components/SharedEnvSecretsCard'
import { ProjectNewMenu } from '../../../components/projects/ProjectNewMenu'
import { ProjectCreateActions } from '../../../components/projects/ProjectCreateActions'
import { AddExistingResources } from '../../../components/projects/AddExistingResources'
import { ProjectHealthLine } from '../../../components/projects/ProjectHealth'
import { rememberViewedProject } from '../../../lib/createProject'
const ConnectionsCard = lazy(
  () => import('../../../components/addresses/ConnectionsCard'),
)
const SecretReuseCard = lazy(
  () => import('../../../components/sharedEnv/SecretReuseCard'),
)
const ProjectSetupCard = lazy(() =>
  import('../../../components/projects/setup/ProjectSetupCard').then((m) => ({
    default: m.ProjectSetupCard,
  })),
)
import { resourceErrorComponent } from '@/components/resourceErrorComponent'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { buttonVariants } from '@/components/ui/button'
import { EmptyState } from '../../../components/ui/empty-state'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { cn } from '@/lib/utils'

// Project detail route: the project's own name plus every app and
// database currently filed under it. Deliberately not a new,
// server-side filtered endpoint (internal/api/projects.go's own package
// doc comment explains why): this route primes the exact same
// appListQueryOptions()/databaseListQueryOptions() the unfiltered
// /apps and /databases pages already prime, and filters client-side by
// project_id here. That keeps this page's data one request away from
// being already-warm (an operator who visited /apps first pays no
// second fetch at all) and keeps the "additive organization, not a
// forced migration" principle honest: /apps and /databases never
// change shape or behavior because this page exists.
//
// Lives at $id/index.tsx rather than $id.tsx directly so that
// $id/environments/$envId.tsx (the environment detail route) attaches
// straight to root instead of being forced into this page's own Outlet:
// routes/projects/$id.tsx is a thin pass-through layout for exactly that
// reason, see its own comment.
// Canvas stays out of the first-load bundle until someone opens that view.
const CanvasPage = lazy(() =>
  import('../../../components/canvas/CanvasPage').then((m) => ({
    default: m.CanvasPage,
  })),
)

export const Route = createFileRoute('/projects/$id/')({
  validateSearch: (
    search: Record<string, unknown>,
  ): {
    view?: string
    node?: string
    tab?: string
    panel?: string
    sheet?: string
    map?: 'locked' | 'wall'
    lens?: CanvasZonesView
    arriving?: string
  } => {
    const view = parseViewMode(search[VIEW_PARAM])
    const lens = parseLens(search[LENS_PARAM])
    // panel: a deploy setting sheet opened from the canvas inspector.
    return {
      ...(view ? { view } : {}),
      ...(lens ? { lens } : {}),
      ...normalizeViewContext(search),
      ...pickStringSearch(search, ['panel', 'sheet', 'arriving']),
      ...(parseMapParam(search.map) ? { map: parseMapParam(search.map) } : {}),
    }
  },
  loader: ({ context: { queryClient }, params: { id } }) =>
    Promise.all([
      queryClient.ensureQueryData(projectDetailQueryOptions(id)),
      queryClient.ensureQueryData(appListQueryOptions()),
      queryClient.ensureQueryData(databaseListQueryOptions()),
      queryClient.ensureQueryData(projectTopologyQueryOptions(id)),
      queryClient.ensureQueryData(environmentListQueryOptions(id)),
      queryClient.ensureQueryData(projectEnvQueryOptions(id)),
    ]),
  component: ProjectDetailPage,
  pendingComponent: ProjectDetailPending,
  errorComponent: resourceErrorComponent('project'),
})

function rowClass(
  focus: ReturnType<typeof parseNode>,
  kind: 'app' | 'database',
  name: string,
): string {
  return focus?.kind === kind && focus.name === name
    ? 'border-l-2 border-state-accent bg-state-selected'
    : 'border-l-2 border-transparent'
}

function ProjectDetailPage() {
  const { id } = Route.useParams()
  const t = useUntypedNamespaceT('createFrom')
  const { t: tCommon } = useTranslation('common')
  const view = useViewMode('project')
  const immersive = useCanvasImmersive(id)
  const canvasShell = useShellMode().mode === 'canvas'
  useEffect(() => {
    rememberViewedProject(id)
  }, [id])
  const { data: project } = useProject(id)
  const { apps: projectApps, databases: projectDatabases } = useProjectModel(id)
  const tc = useUntypedNamespaceT('canvas')
  const tm = useUntypedNamespaceT('projectMove')
  const search = Route.useSearch()
  const focus = parseNode(search.node)
  const focusPath = dashboardPathFor(search)
  useEffect(() => {
    if (!focus) return
    document
      .getElementById(rowAnchorId(focus))
      ?.scrollIntoView({ block: 'center' })
  }, [focus?.kind, focus?.name]) // eslint-disable-line react-hooks/exhaustive-deps
  // Optional convenience only, see useOrganizationListOptional's own doc
  // comment: resolving org_id to a human-readable name is a display
  // nicety, a failed/slow fetch just means the raw id is shown instead.
  const organizationList = useOrganizationListOptional()
  const organizationName = organizationList.data?.find(
    (o) => o.id === project.org_id,
  )?.name

  const externalApps = useExternalApps().data ?? []
  const isEmpty =
    projectApps.length === 0 &&
    projectDatabases.length === 0 &&
    !externalApps.some((a) => a.project_id === id)

  // Phones in the canvas shell get the touch map on the Architecture tab.
  const phoneMap =
    view.isMobile &&
    canvasShell &&
    (search.tab === undefined ||
      search.tab === '' ||
      search.tab === 'architecture')
  // Canvas shell top bar tabs that have a panel (logs, observability, settings).
  const panelTab = canvasShell ? projectPanelTab(search.tab) : null
  if (panelTab) {
    return (
      <Suspense fallback={<ProjectDetailPending />}>
        <ProjectTabPanel projectId={id} tab={panelTab} />
      </Suspense>
    )
  }
  if (view.mode === 'canvas' || immersive || phoneMap) {
    return (
      <Suspense fallback={<ProjectDetailPending />}>
        <CanvasPage projectId={id} context={search} immersive={immersive} />
      </Suspense>
    )
  }

  return (
    <div className="space-y-6">
      <PageTemplate
        breadcrumb={
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <Breadcrumbs projectId={id} />
            <span className="inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs text-muted-foreground ring-1 ring-border">
              <span>{tm('teamLabel')}</span>
              {project.org_id ? (
                <Link
                  to="/organizations/$id"
                  params={{ id: project.org_id }}
                  className="text-foreground hover:underline"
                >
                  {organizationName ?? project.org_id}
                </Link>
              ) : (
                <span className="italic">{tm('teamNone')}</span>
              )}
              <MoveToOrganizationDialog
                projectId={project.id}
                projectName={project.name}
                currentOrgId={project.org_id}
              />
            </span>
          </div>
        }
        title={project.name}
        actions={
          <>
            {isEmpty ? null : <ProjectNewMenu projectId={project.id} />}
            {isEmpty ? null : (
              <Link
                to="/projects/$id/topology"
                params={{ id: project.id }}
                className={cn(
                  buttonVariants({ variant: 'outline', size: 'sm' }),
                )}
              >
                <Share2GlassIcon size="1.4em" aria-hidden="true" />
                {tCommon('projectPage.topology')}
              </Link>
            )}
            <ViewModeSwitch surface="project" />
            {view.available ? null : <CanvasLink projectId={project.id} />}
            <ProjectViewActions
              projectId={project.id}
              projectName={project.name}
            />
          </>
        }
      >
        <div className="mt-2">
          <PendingDraftChip projectId={project.id} projectName={project.name} />
          {projectApps.length > 0 ? (
            <div className="flex text-sm">
              <ProjectHealthLine projectId={project.id} />
            </div>
          ) : null}
        </div>
      </PageTemplate>

      {isEmpty ? (
        <EmptyState
          icon={<FolderGlassIcon className="size-6" />}
          title={t('project.emptyTitle')}
          description={t('project.emptyDescription')}
          action={<ProjectCreateActions projectId={project.id} />}
        >
          <AddExistingResources projectId={project.id} />
        </EmptyState>
      ) : (
        <>
          <ProjectServicesPanel projectId={id} />
          <Suspense fallback={null}>
            <ConnectionsCard project={id} />
          </Suspense>
          <ExternalAppsCard projectId={id} />
          {focus && focusPath ? (
            <p className="flex items-center gap-2 text-sm text-muted-foreground">
              <span>
                {tc('focus.selected', { kind: focus.kind, name: focus.name })}
              </span>
              <a href={focusPath} className="text-foreground hover:underline">
                {tc(search.tab ? 'focus.openTab' : 'focus.open', {
                  tab: search.tab,
                })}
              </a>
            </p>
          ) : null}
          {projectApps.length > 0 ? (
            <Card className="pb-0">
              <CardHeader>
                <CardTitle className="flex items-center gap-2">
                  <PackageGlassIcon className="size-5" />
                  {tCommon('projectPage.apps')}
                </CardTitle>
              </CardHeader>
              <CardContent className="p-0">
                <div className="border-t border-border">
                  {projectApps.map((app) => (
                    <div
                      key={app.name}
                      id={rowAnchorId({ kind: 'app', name: app.name })}
                      className={rowClass(focus, 'app', app.name)}
                    >
                      <AppRow app={app} />
                    </div>
                  ))}
                </div>
              </CardContent>
            </Card>
          ) : null}

          {projectDatabases.length > 0 ? (
            <Card className="pb-0">
              <CardHeader>
                <CardTitle className="flex items-center gap-2">
                  <DatabaseGlassIcon className="size-5" />
                  {tCommon('projectPage.databases')}
                </CardTitle>
              </CardHeader>
              <CardContent className="p-0">
                <div className="border-t border-border">
                  {projectDatabases.map((database) => (
                    <div
                      key={database.name}
                      id={rowAnchorId({
                        kind: 'database',
                        name: database.name,
                      })}
                      className={rowClass(focus, 'database', database.name)}
                    >
                      <DatabaseRow database={database} />
                    </div>
                  ))}
                </div>
              </CardContent>
            </Card>
          ) : null}
        </>
      )}

      <Suspense fallback={null}>
        <ProjectSetupCard key={project.id} projectId={project.id} />
      </Suspense>
      <ProjectActivity apps={projectApps.map((a) => a.name)} />
      <ProjectEnvironmentsPanel projectId={project.id} />
      <QuotaCard scope="project" scopeId={project.id} />
      <ProjectSpendCard projectId={project.id} projectName={project.name} />
      <RestorePointsCard projectId={project.id} projectName={project.name} />
      {isEmpty ? null : (
        <RecoveryDrillCard projectId={project.id} projectName={project.name} />
      )}
      <ArtifactRetentionCard projectId={project.id} />
      <ImageSigningCard projectId={project.id} />
      <ScanPolicyCard projectId={project.id} />
      <RiskyApprovalsSwitch projectId={project.id} />
      <ProjectEnvEditor projectId={project.id} />
      <SharedEnvSecretsCard scope="project" id={project.id} />
      <Suspense fallback={null}>
        <SecretReuseCard key={project.id} projectId={project.id} />
      </Suspense>
    </div>
  )
}

// fetchProject (queries/projects.ts) throws a plain ApiError for a 404,
// mirroring NodeDetailError/DatabaseDetailError.
// Route-level fallback for the loader's pending phase: the project's own
// name isn't known yet, so this shows a generic title placeholder above
// RowSkeleton rows for both the apps and databases cards, mirroring
// routes/organizations/$id.tsx's own pendingComponent shape.
function ProjectDetailPending() {
  const { t } = useTranslation('common')
  return (
    <div className="space-y-6">
      <div className="h-6 w-48 animate-pulse motion-reduce:animate-none rounded bg-muted" />
      <Card className="pb-0">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <PackageGlassIcon className="size-5" />
            {t('projectPage.apps')}
          </CardTitle>
        </CardHeader>
        <CardContent className="p-0">
          <div className="border-t border-border">
            {Array.from({ length: 3 }, (_, i) => (
              <AppRowSkeleton key={i} />
            ))}
          </div>
        </CardContent>
      </Card>
      <Card className="pb-0">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <DatabaseGlassIcon className="size-5" />
            {t('projectPage.databases')}
          </CardTitle>
        </CardHeader>
        <CardContent className="p-0">
          <div className="border-t border-border">
            {Array.from({ length: 2 }, (_, i) => (
              <DatabaseRowSkeleton key={i} />
            ))}
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
