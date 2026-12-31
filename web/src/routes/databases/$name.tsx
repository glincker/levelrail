import { createFileRoute, Outlet, useRouterState } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { usePageTitle } from '../../hooks/usePageTitle'
import {
  databaseDetailQueryOptions,
  databaseStatusQueryOptions,
  useDatabase,
  useDatabaseStatus,
} from '../../queries/databases'
import { summarizeDatabaseStatus } from '../../lib/databaseStatus'
import { Breadcrumbs } from '../../components/Breadcrumbs'
import { StuckPanel } from '../../components/StuckPanel'
import { useCachedProvision } from '../../queries/databaseProvision'
import { ManagedByStackBanner } from '../../components/stacks/ManagedByStackNotice'
import { DatabaseActionBar } from '../../components/databases/DatabaseActionBar'
import { IacExportButton } from '../../components/IacExportButton'
import { IacImportPreview } from '../../components/IacImportPreview'
import { DatabasePaletteActions } from '../../components/databases/DatabasePaletteActions'
import {
  parseDatabaseAction,
  parseDatabaseDialog,
  type DatabaseDialog,
  type DatabasePaletteAction,
} from '../../lib/paletteAction'
import { DatabaseDialogActions } from '../../components/databases/DatabaseDialogActions'
import { DeleteExternalDatabaseDialog } from '../../components/ExternalDatabaseOverview'
import { resourceErrorComponent } from '@/components/resourceErrorComponent'
import { EngineMark } from '@/components/EngineMark'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { statusText } from '../../lib/statusText'

// Last path segment to the sidebar's own label for that page.
const SECTION_KEYS: Readonly<Record<string, string>> = {
  overview: 'databases:home.nav.overview',
  explorer: 'databases:home.nav.explorer',
  console: 'databases:home.nav.query',
  branches: 'databases:home.nav.branches',
  extensions: 'dbExtensions:title',
  network: 'dbNav:nav.networking',
  networking: 'dbNav:nav.networking',
  access: 'dbNav:nav.access',
  credentials: 'dbNav:nav.credentials',
  metrics: 'databases:home.monitoring.metrics',
  logs: 'databases:home.monitoring.logs',
  'slow-queries': 'databases:home.monitoring.slow',
  integrations: 'databases:home.nav.integrations',
  settings: 'databases:home.nav.settings',
}

// Layout route: primes the database and status queries once so the section
// routes and sidebar read the same cache.
export const Route = createFileRoute('/databases/$name')({
  loader: ({ context: { queryClient }, params: { name } }) =>
    Promise.all([
      queryClient.ensureQueryData(databaseDetailQueryOptions(name)),
      queryClient.ensureQueryData(databaseStatusQueryOptions(name)),
    ]),
  validateSearch: (
    search: Record<string, unknown>,
  ): {
    action?: DatabasePaletteAction
    created?: '1'
    dialog?: DatabaseDialog
    restore_at?: string
  } => {
    const action = parseDatabaseAction(search.action)
    const dialog = parseDatabaseDialog(search.dialog)
    return {
      ...(action ? { action } : {}),
      ...(dialog ? { dialog } : {}),
      ...(typeof search.restore_at === 'string' &&
      !Number.isNaN(Date.parse(search.restore_at))
        ? { restore_at: search.restore_at }
        : {}),
      ...(search.created === '1' || search.created === 1
        ? { created: '1' as const }
        : {}),
    }
  },
  component: DatabaseDetailLayout,
  pendingComponent: DatabaseDetailSkeleton,
  errorComponent: resourceErrorComponent('database'),
})

function DatabaseDetailLayout() {
  const { name } = Route.useParams()
  const { action, dialog } = Route.useSearch()
  const { data: database } = useDatabase(name)
  const attempt = useCachedProvision(name)
  // While the image is still coming, "not ready" is expected. A failed attempt keeps the panel.
  const provisioning = attempt
    ? attempt.status === 'in_progress'
    : database.provision_state === 'pending'
  const { data: conditions } = useDatabaseStatus(name)
  const status = summarizeDatabaseStatus(conditions)
  const { t } = useTranslation(['databases', 'dbNav', 'dbExtensions'])
  useTranslation('statusText', { useSuspense: false })
  const section = useRouterState({
    select: (s) => s.location.pathname.split('/').filter(Boolean).pop(),
  })
  const sectionKey = section ? SECTION_KEYS[section] : undefined
  usePageTitle(database.name, sectionKey ? t(sectionKey) : undefined)

  return (
    <PageTemplate
      title={database.name}
      logo={
        <span className="flex size-12 items-center justify-center rounded-xl border border-border bg-card">
          <EngineMark engine={database.engine} className="size-7" />
        </span>
      }
      breadcrumb={
        <Breadcrumbs projectId={database.project_id} page={database.name} />
      }
      status={
        <Badge variant={status.variant}>{statusText(status.label)}</Badge>
      }
      actions={
        database.external ? (
          <DeleteExternalDatabaseDialog name={database.name} />
        ) : (
          <>
            <IacExportButton kind="database" name={database.name} />
            <IacImportPreview name={database.name} />
            <DatabaseActionBar database={database} />
          </>
        )
      }
    >
      {database.external ? null : (
        <DatabasePaletteActions database={database} action={action} />
      )}
      {database.external ? null : (
        <DatabaseDialogActions
          database={database.name}
          engine={database.engine}
          dialog={dialog}
        />
      )}
      <ManagedByStackBanner stack={database.managed_by_stack} />
      {database.external || provisioning ? null : (
        <StuckPanel kind="database" name={database.name} />
      )}
      <Outlet />
    </PageTemplate>
  )
}

// Mirrors this layout's real header plus routes/databases/$name/overview.tsx's
// own card stack (Overview dl, conditions, public access, backups, restore),
// since the loader here blocks that whole outlet, not just the header.
function DatabaseDetailSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <Skeleton className="h-4 w-40" />
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <Skeleton className="h-6 w-40" />
          <Skeleton className="h-5 w-16 rounded-full" />
        </div>
        <div className="flex items-center gap-2">
          <Skeleton className="h-9 w-20 rounded-md" />
          <Skeleton className="h-9 w-20 rounded-md" />
        </div>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>
            <Skeleton className="h-4 w-20" />
          </CardTitle>
        </CardHeader>
        <CardContent>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-3">
            {Array.from({ length: 5 }, (_, i) => (
              <div key={i} className="space-y-1">
                <Skeleton className="h-3 w-16" />
                <Skeleton className="h-4 w-24" />
              </div>
            ))}
          </div>
        </CardContent>
      </Card>

      {Array.from({ length: 3 }, (_, i) => (
        <Card key={i}>
          <CardHeader>
            <CardTitle>
              <Skeleton className="h-4 w-32" />
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-2">
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-2/3" />
          </CardContent>
        </Card>
      ))}
    </div>
  )
}
