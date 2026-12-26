import { Suspense, lazy, useRef } from 'react'
import { Link, createFileRoute, useNavigate } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useVirtualizer } from '@tanstack/react-virtual'
import { ArrowLeftRightGlassIcon, LayersGlassIcon } from '@thesvg/ui-react'
import { EnvironmentNoApps } from '../../../../components/environments/EnvironmentNoApps'
import {
  projectDetailQueryOptions,
  useProject,
} from '../../../../queries/projects'
import {
  environmentListQueryOptions,
  useEnvironments,
} from '../../../../queries/environments'
import { environmentEnvQueryOptions } from '../../../../queries/environmentEnv'
import { appListQueryOptions } from '../../../../queries/apps'
import { Breadcrumbs } from '../../../../components/Breadcrumbs'
import { DeleteEnvironmentDialog } from '../../../../components/DeleteEnvironmentDialog'
import { CloneEnvironmentDialog } from '../../../../components/CloneEnvironmentDialog'
import { ProtectedEnvironmentToggle } from '../../../../components/ProtectedEnvironmentToggle'
import { EnvironmentEnvEditor } from '../../../../components/EnvironmentEnvEditor'
import { EnvironmentDefaultsCard } from '../../../../components/environments/EnvironmentDefaultsCard'
import { QuotaCard } from '../../../../components/teams/QuotaCard'
import { AllowedBuildersCard } from '../../../../components/environments/AllowedBuildersCard'
import { EnvironmentHoursCard } from '../../../../components/environments/EnvironmentHoursCard'
import { PromotionHistoryCard } from '../../../../components/environments/PromotionHistoryCard'
import { SharedEnvSecretsCard } from '../../../../components/SharedEnvSecretsCard'
import { AppRow, RowSkeleton } from '../../../../components/AppRow'
import { routeErrorMessage } from '../../../../lib/apiError'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { ManagedByStackBanner } from '../../../../components/stacks/ManagedByStackNotice'

const EnvironmentApprovals = lazy(() =>
  import('../../../../components/environments/EnvironmentApprovals').then(
    (m) => ({ default: m.EnvironmentApprovals }),
  ),
)

// Environment detail route: the one place an operator can see every app
// tagged with a specific staging/production-style label, plus jump to a
// sibling environment in the same project. Environments have no fetch-
// by-id endpoint of their own (internal/api/environments.go), only
// list-by-project, so this loads the project's whole environment list
// (already cheap, environmentListQueryOptions) and finds this one by id
// client-side, the same shape routes/projects/$id.tsx already uses for
// apps/databases filtered out of their own unfiltered lists.
export const Route = createFileRoute('/projects/$id/environments/$envId')({
  loader: ({ context: { queryClient }, params: { id, envId } }) =>
    Promise.all([
      queryClient.ensureQueryData(projectDetailQueryOptions(id)),
      queryClient.ensureQueryData(environmentListQueryOptions(id)),
      queryClient.ensureQueryData(appListQueryOptions()),
      // A stale/mistyped envId 404s here; caught rather than propagated,
      // since EnvironmentEnvEditor only renders once the component's own
      // client-side existence check (this file's own doc comment) has
      // already passed, and that path should get the friendlier
      // "Environment not found" message below, not this route's generic
      // error page.
      queryClient
        .ensureQueryData(environmentEnvQueryOptions(envId))
        .catch(() => undefined),
    ]),
  component: EnvironmentDetailPage,
  pendingComponent: EnvironmentDetailPending,
  errorComponent: EnvironmentDetailError,
})

function EnvironmentDetailPage() {
  const { id, envId } = Route.useParams()
  const navigate = useNavigate()
  const { data: project } = useProject(id)
  const { data: environments } = useEnvironments(id)
  const { data: apps } = useSuspenseQuery(appListQueryOptions())
  const environment = environments.find((e) => e.id === envId)
  const siblingEnvironments = environments.filter((e) => e.id !== envId)
  const envApps = apps.filter((a) => a.environment_id === envId)
  const parentRef = useRef<HTMLDivElement>(null)

  const virtualizer = useVirtualizer({
    count: envApps.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => 64,
    overscan: 8,
  })

  if (!environment) {
    return (
      <Alert variant="destructive">
        <AlertDescription>
          <p>Environment not found in project &ldquo;{project.name}&rdquo;.</p>
          <Link
            to="/projects/$id"
            params={{ id }}
            className="mt-2 inline-block underline"
          >
            Back to {project.name}
          </Link>
        </AlertDescription>
      </Alert>
    )
  }

  return (
    <PageTemplate
      breadcrumb={<Breadcrumbs projectId={id} environmentId={envId} />}
      title={
        <span className="flex items-center gap-2">
          <LayersGlassIcon className="size-5 text-muted-foreground" />
          {environment.name}
        </span>
      }
      actions={
        <div className="flex items-center gap-4">
          {siblingEnvironments.length > 0 ? (
            <Button
              variant="outline"
              size="sm"
              nativeButton={false}
              render={
                <Link
                  to="/projects/$id/environments/compare"
                  params={{ id }}
                  search={{ a: envId }}
                />
              }
            >
              <ArrowLeftRightGlassIcon
                className="size-5"
                data-icon="inline-start"
              />
              Compare
            </Button>
          ) : null}
          <ProtectedEnvironmentToggle
            id={environment.id}
            name={environment.name}
            protectedFlag={environment.protected}
            projectId={id}
          />
          <CloneEnvironmentDialog
            environmentId={environment.id}
            environmentName={environment.name}
            projectId={id}
          />
          <DeleteEnvironmentDialog
            id={environment.id}
            name={environment.name}
            projectId={id}
            onDeleted={() => {
              void navigate({ to: '/projects/$id', params: { id } })
            }}
          />
        </div>
      }
    >
      <ManagedByStackBanner stack={environment.managed_by_stack} />
      <Suspense fallback={null}>
        <EnvironmentApprovals environmentId={envId} />
      </Suspense>
      <EnvironmentEnvEditor environmentId={envId} />
      <SharedEnvSecretsCard scope="environment" id={envId} />
      <AllowedBuildersCard environmentId={envId} />
      <QuotaCard scope="environment" scopeId={envId} />
      <EnvironmentDefaultsCard environmentId={envId} />
      <EnvironmentHoursCard envId={envId} apps={envApps.map((a) => a.name)} />
      <PromotionHistoryCard projectId={id} envId={envId} />

      {siblingEnvironments.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[13px] font-medium text-muted-foreground">
            Other environments
          </span>
          {siblingEnvironments.map((sibling) => (
            <Link
              key={sibling.id}
              to="/projects/$id/environments/$envId"
              params={{ id, envId: sibling.id }}
            >
              <Badge variant="outline" className="hover:bg-muted">
                {sibling.name}
              </Badge>
            </Link>
          ))}
        </div>
      ) : null}

      {envApps.length === 0 ? (
        <EnvironmentNoApps
          projectId={id}
          environmentName={environment.name}
          projectApps={apps
            .filter((a) => a.project_id === id)
            .map((a) => a.name)}
        />
      ) : (
        <Card ref={parentRef} className="h-[70vh] gap-0 overflow-auto py-0">
          <div
            style={{
              height: virtualizer.getTotalSize(),
              position: 'relative',
            }}
          >
            {virtualizer.getVirtualItems().map((virtualRow) => {
              const app = envApps[virtualRow.index]
              if (!app) {
                return null
              }
              return (
                <div
                  key={virtualRow.key}
                  data-index={virtualRow.index}
                  ref={virtualizer.measureElement}
                  style={{
                    position: 'absolute',
                    top: 0,
                    left: 0,
                    width: '100%',
                    transform: `translateY(${virtualRow.start}px)`,
                  }}
                >
                  <AppRow app={app} />
                </div>
              )
            })}
          </div>
        </Card>
      )}
    </PageTemplate>
  )
}

// Route-level fallback for the loader's pending phase: the environment's
// own name isn't known yet, so this shows a generic title placeholder
// above RowSkeleton rows for the tagged-apps list, mirroring
// routes/organizations/$id.tsx's own pendingComponent shape.
function EnvironmentDetailPending() {
  return (
    <div className="space-y-6">
      <div className="h-6 w-48 animate-pulse motion-reduce:animate-none rounded bg-muted" />
      <Card className="gap-0 py-0">
        {Array.from({ length: 4 }, (_, i) => (
          <RowSkeleton key={i} />
        ))}
      </Card>
    </div>
  )
}

function EnvironmentDetailError({ error }: { error: unknown }) {
  return (
    <Alert variant="destructive">
      <AlertDescription>
        <p>{routeErrorMessage(error)}</p>
        <Link to="/projects" className="mt-2 inline-block underline">
          Back to projects
        </Link>
      </AlertDescription>
    </Alert>
  )
}
