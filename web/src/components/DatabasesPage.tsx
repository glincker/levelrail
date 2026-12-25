import { lazy, Suspense, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, DatabaseGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { Card, CardContent } from '@/components/ui/card'
import { DataTableCard } from '@/components/ui/data-table-card'
import { usePersistedFlag } from '../hooks/usePersistedFlag'
import { DATABASES_CARDS_KEY } from '../lib/databasesFilter'
import type { DatabaseListEntry } from '../types/databaseDetail'
import { ConnectDatabaseDialog } from './ConnectDatabaseDialog'
import { ConnectHostedDialog } from './ConnectHostedDialog'
import { CreateDatabaseDialog } from './CreateDatabaseDialog'
import { DatabasesEnginePicker } from './DatabasesEnginePicker'
import { DatabasesTable } from './DatabasesTable'
import { PageBanner, type PageBannerSize } from './PageBanner'

const DatabasesDiagram = lazy(() =>
  import('./banners/DatabasesDiagram').then((m) => ({
    default: m.DatabasesDiagram,
  })),
)

const SchemaCompareButton = lazy(() =>
  import('./databases/home/SchemaCompareButton').then((m) => ({
    default: m.SchemaCompareButton,
  })),
)

function noop() {}

const DESCRIPTION_KEY = {
  banner: 'databases:banner.description',
  list: 'databases:list.description',
} as const

export function DatabasesShell({
  size,
  empty,
  summary,
  children,
}: Readonly<{
  size: PageBannerSize
  empty: boolean
  /** What the list holds, shown under the title in place of the pitch. */
  summary?: string
  children: ReactNode
}>) {
  return (
    <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
      <PageBanner
        icon={<DatabaseGlassIcon size="1.4em" />}
        titleKey="databases:banner.title"
        descriptionKey={DESCRIPTION_KEY[empty ? 'banner' : 'list']}
        descriptionText={summary}
        action={
          <>
            {empty ? null : (
              <Suspense fallback={null}>
                <SchemaCompareButton />
              </Suspense>
            )}
            <ConnectDatabaseDialog />
            <ConnectHostedDialog />
            <CreateDatabaseDialog />
          </>
        }
        illustration={
          <Suspense fallback={null}>
            <DatabasesDiagram size={size} />
          </Suspense>
        }
        size={size}
      />
      {children}
    </div>
  )
}

export function DatabasesPage({
  databases,
  onPickEngine,
}: Readonly<{
  databases: readonly DatabaseListEntry[]
  onPickEngine?: (engineId: string) => void
}>) {
  const isEmpty = databases.length === 0
  return (
    <DatabasesShell size={isEmpty ? 'hero' : 'compact'} empty={isEmpty}>
      {isEmpty ? (
        <DatabasesEnginePicker onPick={onPickEngine ?? noop} />
      ) : (
        <DatabasesTable databases={databases} />
      )}
    </DatabasesShell>
  )
}

const PENDING_ROWS = 4

// Mirrors the loaded view (table card or tile grid) so nothing jumps on resolve.
export function DatabasesPending() {
  const { t } = useTranslation('databases')
  const [cards] = usePersistedFlag(DATABASES_CARDS_KEY, false)
  const rows = Array.from({ length: PENDING_ROWS }, (_, i) => i)
  return (
    <DatabasesShell size="compact" empty={false} summary={t('list.loading')}>
      <div role="status" aria-label={t('list.loading')}>
        {cards ? (
          <div className="@container">
            <ul className="grid grid-cols-1 gap-3 @xl:grid-cols-2 @4xl:grid-cols-3 @6xl:grid-cols-4">
              {rows.map((i) => (
                <li key={i} className="flex">
                  <Card size="sm" className="w-full">
                    <CardContent>
                      <Skeleton className="h-20 w-full" />
                    </CardContent>
                  </Card>
                </li>
              ))}
            </ul>
          </div>
        ) : (
          <DataTableCard title={t('list.cardTitle')} titleHidden>
            <div className="space-y-2 p-(--card-spacing)">
              {rows.map((i) => (
                <Skeleton key={i} className="h-12 w-full" />
              ))}
            </div>
          </DataTableCard>
        )}
      </div>
    </DatabasesShell>
  )
}

export function DatabasesError({ message }: Readonly<{ message: string }>) {
  const { t } = useTranslation('databases')
  return (
    <DatabasesShell size="compact" empty={false}>
      <div role="alert">
        <EmptyState
          icon={
            <CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />
          }
          title={t('list.errorTitle')}
          description={`${t('list.errorBody')} ${message}`}
          action={
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                globalThis.location.reload()
              }}
            >
              {t('list.retry')}
            </Button>
          }
        />
      </div>
    </DatabasesShell>
  )
}
