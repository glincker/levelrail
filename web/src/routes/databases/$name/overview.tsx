import { lazy, Suspense } from 'react'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useDatabase, useDatabaseStatus } from '../../../queries/databases'
import { ConditionsPanel } from '../../../components/ConditionsPanel'
import { PlacementCard } from '../../../components/PlacementCard'
import {
  KeyFacts,
  ServiceSummary,
} from '../../../components/databases/home/OverviewSummary'
import { BackupsSection } from '../../../components/BackupsSection'
import { AdvisorFindings } from '../../../components/databases/AdvisorFindings'
import { NoBackupsCard } from '../../../components/databases/NoBackupsCard'
import { engineHasBackups } from '@/lib/databaseCatalog'
import { isCacheEngine } from '@/lib/cacheAccess'
import { PointInTimeRestoreSection } from '../../../components/PointInTimeRestoreSection'
import { MajorUpgradeCard } from '../../../components/MajorUpgradeCard'
import { DatabasePublicAccessCard } from '../../../components/DatabasePublicAccessCard'
import { DatabasePoolerCard } from '../../../components/DatabasePoolerCard'
import { useProjectListOptional } from '../../../queries/projects'
import { ExternalDatabaseOverview } from '../../../components/ExternalDatabaseOverview'
import { ExternalDbBackups } from '../../../components/databases/ExternalDbBackups'
import { SchemaTimeline } from '../../../components/databases/SchemaTimeline'
import { Card, CardContent } from '@/components/ui/card'
import { ResourceLabelsCard } from '../../../components/ResourceLabelsCard'
import { DatabaseLinksCard } from '../../../components/databases/DatabaseLinksCard'
const ConnectionCard = lazy(() =>
  import('../../../components/databases/overview/ConnectionCard').then((m) => ({
    default: m.ConnectionCard,
  })),
)
const CacheConnectionCard = lazy(() =>
  import('../../../components/databases/overview/CacheConnectionCard').then(
    (m) => ({ default: m.CacheConnectionCard }),
  ),
)
const HealthFiguresCard = lazy(() =>
  import('../../../components/databases/overview/HealthFiguresCard').then(
    (m) => ({ default: m.HealthFiguresCard }),
  ),
)
const DatabaseDataActionsCard = lazy(() =>
  import('../../../components/databases/DatabaseDataActionsCard').then((m) => ({
    default: m.DatabaseDataActionsCard,
  })),
)
const DatabaseParamsCard = lazy(() =>
  import('../../../components/databases/DatabaseParamsCard').then((m) => ({
    default: m.DatabaseParamsCard,
  })),
)
const RedisUsageCard = lazy(() =>
  import('../../../components/databases/RedisUsageCard').then((m) => ({
    default: m.RedisUsageCard,
  })),
)
const NewDatabaseConnectPanel = lazy(() =>
  import('../../../components/databases/NewDatabaseConnectPanel').then((m) => ({
    default: m.NewDatabaseConnectPanel,
  })),
)
const ReadCopiesCard = lazy(() =>
  import('../../../components/databases/overview/ReadCopiesCard').then((m) => ({
    default: m.ReadCopiesCard,
  })),
)
const ProvisioningPanel = lazy(() =>
  import('../../../components/databases/ProvisioningPanel').then((m) => ({
    default: m.ProvisioningPanel,
  })),
)
const OplogCaptureCard = lazy(() =>
  import('../../../components/databases/OplogCaptureCard').then((m) => ({
    default: m.OplogCaptureCard,
  })),
)
const DatabaseSleepCard = lazy(() =>
  import('../../../components/sleep/DatabaseSleepCard').then((m) => ({
    default: m.DatabaseSleepCard,
  })),
)
const UpgradeRehearsalPanel = lazy(() =>
  import('../../../components/databases/UpgradeRehearsalPanel').then((m) => ({
    default: m.UpgradeRehearsalPanel,
  })),
)
import { PageToc, type TocItem } from '@/components/PageToc'
import { useCachedProvision } from '../../../queries/databaseProvision'
import { useTranslation } from 'react-i18next'
import { DatabaseWiring } from '../../../components/databases/overview/DatabaseWiring'
import { StatusHeader } from '../../../components/databases/overview/StatusHeader'
import { Skeleton } from '@/components/ui/skeleton'
import { OptimiseHint } from '../../../components/resourceAdvisor/ResourceAdvisorTile'

// Reads database and conditions from the cache the layout route primed.
export const Route = createFileRoute('/databases/$name/overview')({
  component: OverviewSection,
})

function OverviewSection() {
  const { name } = Route.useParams()
  const { created, restore_at: restoreAt } = Route.useSearch()
  const navigate = useNavigate()
  const { data: database } = useDatabase(name)
  const { data: conditions } = useDatabaseStatus(name)
  const { t } = useTranslation('dbOverview')
  const attempt = useCachedProvision(name)
  // Optional convenience only, see useProjectListOptional's own doc
  // comment: resolving project_id to a name is a display nicety.
  const projectList = useProjectListOptional()
  const projectName = projectList.data?.find(
    (p) => p.id === database.project_id,
  )?.name

  const toc: TocItem[] = [
    'wiring',
    'details',
    'labels',
    'connection',
    'access',
    'backups',
    'placement',
    'status',
    ...(database.engine === 'postgres' ? ['upgrade'] : []),
  ].map((id) => ({
    id,
    label: t(`toc.sections.${id}` as 'toc.sections.wiring'),
  }))

  if (database.external) {
    return (
      <div className="space-y-4">
        <ExternalDatabaseOverview db={database.external} />
        <ExternalDbBackups name={database.name} />
        {/* External databases have no monitoring pages, so the advisor lives here. */}
        <AdvisorFindings databaseName={database.name} />
      </div>
    )
  }

  return (
    <div className="space-y-6">
      <PageToc items={toc} />
      <OptimiseHint kind="database" name={name} />
      <Suspense fallback={null}>
        <ProvisioningPanel
          name={name}
          hideWhenReady
          engine={database.engine}
          stored={{
            version: database.version,
            resources: database.resources ?? undefined,
            backup_target_id: database.backup_target_id,
            backup_schedule: database.backup_schedule,
            backup_retain: database.backup_retain,
            backup_retain_days: database.backup_retain_days,
          }}
          onDiscarded={(recreate) => {
            void navigate({
              to: '/databases',
              search: recreate ? { create: '1' } : {},
            })
          }}
        />
      </Suspense>
      <StatusHeader database={database} conditions={conditions} />
      {(
        attempt ? attempt.status !== 'ready' : database.provision_state
      ) ? null : (
        <Suspense fallback={null}>
          <DatabaseSleepCard name={database.name} />
        </Suspense>
      )}
      {created ? (
        <Suspense fallback={null}>
          <NewDatabaseConnectPanel
            database={database}
            onDismiss={() => {
              void navigate({
                to: '/databases/$name/overview',
                params: { name },
                search: {},
                replace: true,
              })
            }}
          />
        </Suspense>
      ) : null}
      {database.engine === 'postgres' && !database.provision_state ? (
        <Suspense fallback={null}>
          <HealthFiguresCard name={database.name} />
        </Suspense>
      ) : null}
      {database.engine === 'postgres' && !database.provision_state ? (
        <Suspense fallback={null}>
          <ReadCopiesCard
            name={database.name}
            primaryNodeId={database.node_id}
          />
        </Suspense>
      ) : null}
      <div id="wiring" className="scroll-mt-20">
        <DatabaseWiring
          database={database}
          conditions={conditions}
          projectName={projectName}
        />
      </div>
      <div id="labels" className="scroll-mt-20">
        <ResourceLabelsCard path="databases" name={name} />
      </div>
      <div
        id="details"
        className="grid scroll-mt-20 items-start gap-4 lg:grid-cols-[1fr_18rem]"
      >
        <ServiceSummary database={database} />
        <KeyFacts database={database} projectName={projectName} />
      </div>

      <div id="connection" className="scroll-mt-20 space-y-6">
        {database.provision_state ? null : (
          <Suspense
            fallback={
              <Card aria-hidden="true">
                <CardContent className="space-y-3">
                  <Skeleton className="h-6 w-48" />
                  <Skeleton className="h-10 w-full" />
                </CardContent>
              </Card>
            }
          >
            <ConnectionCard database={database} />
          </Suspense>
        )}
        {!database.provision_state && isCacheEngine(database.engine) ? (
          <Suspense fallback={null}>
            <CacheConnectionCard database={database} />
          </Suspense>
        ) : null}
        <div id="connect-app" className="scroll-mt-20">
          <DatabaseLinksCard database={database.name} />
        </div>
        {engineHasBackups(database.engine) ? (
          <Suspense fallback={null}>
            <DatabaseDataActionsCard
              database={database.name}
              engine={database.engine}
            />
          </Suspense>
        ) : null}
      </div>

      <div id="access" className="scroll-mt-20 space-y-6">
        <DatabasePublicAccessCard database={database} />
        <DatabasePoolerCard database={database} />
        {!database.provision_state &&
        ['redis', 'valkey', 'keydb', 'dragonfly'].includes(database.engine) ? (
          <Suspense fallback={null}>
            <RedisUsageCard key={database.name} database={database.name} />
          </Suspense>
        ) : null}
        <div id="parameters" className="scroll-mt-20">
          <Suspense fallback={null}>
            <DatabaseParamsCard database={database.name} />
          </Suspense>
        </div>
      </div>

      <div id="backups" className="scroll-mt-20 space-y-6">
        {engineHasBackups(database.engine) ? (
          <>
            <BackupsSection database={database} />
            <PointInTimeRestoreSection
              database={database}
              restoreAt={restoreAt}
            />
          </>
        ) : (
          <NoBackupsCard engine={database.engine} />
        )}
        {database.engine === 'mongodb' ? (
          <Suspense fallback={null}>
            <OplogCaptureCard database={database} />
          </Suspense>
        ) : null}
      </div>

      <div id="placement" className="scroll-mt-20">
        <PlacementCard
          kind="database"
          name={database.name}
          currentNodeId={database.node_id}
          currentNodeName={database.node_name}
          currentNodeIsLocal={database.node_is_local}
        />
      </div>

      <div id="status" className="scroll-mt-20">
        <ConditionsPanel conditions={conditions} />
      </div>

      {database.engine === 'postgres' ? (
        <div id="upgrade" className="scroll-mt-20 space-y-6">
          <MajorUpgradeCard database={database} />
          <Suspense fallback={null}>
            <UpgradeRehearsalPanel name={database.name} />
          </Suspense>
        </div>
      ) : null}

      {['postgres', 'mysql', 'mariadb'].includes(database.engine) ? (
        <SchemaTimeline databaseName={database.name} />
      ) : null}
    </div>
  )
}
