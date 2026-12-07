import { lazy, Suspense, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, DatabaseGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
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

function noop() {}

const DESCRIPTION_KEY = {
  banner: 'databases:banner.description',
  list: 'databases:list.description',
} as const

export function DatabasesShell({
  size,
  empty,
  children,
}: Readonly<{
  size: PageBannerSize
  empty: boolean
  children: ReactNode
}>) {
  return (
    <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
      <PageBanner
        icon={<DatabaseGlassIcon size="1.4em" />}
        titleKey="databases:banner.title"
        descriptionKey={DESCRIPTION_KEY[empty ? 'banner' : 'list']}
        action={
          <>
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

export function DatabasesPending() {
  const { t } = useTranslation('databases')
  return (
    <DatabasesShell size="compact" empty={false}>
      <div
        role="status"
        aria-label={t('list.loading')}
        className="space-y-2 rounded-xl border border-border bg-card p-4"
      >
        {Array.from({ length: 4 }, (_, i) => (
          <Skeleton key={i} className="h-12 w-full" />
        ))}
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
