import { lazy, Suspense, useState } from 'react'
import { NativeSelect } from '@/components/ui/native-select'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  RefreshCwGlassIcon,
  RestoreGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { TabPageHeader } from '@/components/ui/tab-page-header'
import { HelpLink } from '@/components/HelpLink'
import { toast } from '@/components/ui/toast'
import { useCheckForUpdates } from '@/queries/updates'
import { formatRelative } from '@/components/kit/formatRelative'
import { PageTemplate } from '../shell/PageTemplate'
import {
  UPDATE_CLASSES,
  UPDATE_RISKS,
  useUpdateCenter,
  type UpdateCenter,
} from '../../queries/updateCenter'
import {
  filterClasses,
  parseUpdateCenterSearch,
  type UpdateCenterSearch,
} from './filters'
import { UpdateClassSection } from './UpdateClassSection'

const BulkApplyDialog = lazy(() => import('./BulkApplyDialog'))
const AppStopsSection = lazy(() => import('./AppStopsSection'))
const LanguageFleetSection = lazy(
  () => import('../languageVersions/LanguageFleetSection'),
)

function BulkApply({ data }: { data: UpdateCenter }) {
  const { t } = useTranslation('updateCenter')
  const [open, setOpen] = useState(false)
  const total = data.classes
    .flatMap((c) => c.items)
    .filter((i) => i.bulk).length
  if (total === 0 && !open) return null
  return (
    <>
      <Button
        size="sm"
        className="self-start"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('bulk.button', { total })}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <BulkApplyDialog
            data={data}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

interface Props {
  search: UpdateCenterSearch
  onSearchChange: (next: UpdateCenterSearch) => void
}

function Filters({
  data,
  search,
  onSearchChange,
}: Props & { data: UpdateCenter }) {
  const { t } = useTranslation('updateCenter')
  const pendingOf = (id: string) =>
    data.classes.find((c) => c.class === id)?.pending ?? 0
  return (
    <div className="flex flex-wrap items-end gap-3">
      <label className="flex min-w-0 flex-1 flex-col gap-1 text-xs text-muted-foreground sm:flex-none">
        {t('filter.class')}
        <NativeSelect
          className="min-w-0"
          value={search.class ?? ''}
          onChange={(e) => {
            onSearchChange(
              parseUpdateCenterSearch({ ...search, class: e.target.value }),
            )
          }}
        >
          <option value="">
            {t('filter.allClasses', { count: data.pending_total })}
          </option>
          {UPDATE_CLASSES.map((id) => (
            <option key={id} value={id}>
              {`${t(`class.${id}`)} (${String(pendingOf(id))})`}
            </option>
          ))}
        </NativeSelect>
      </label>
      <label className="flex min-w-0 flex-1 flex-col gap-1 text-xs text-muted-foreground sm:flex-none">
        {t('filter.risk')}
        <NativeSelect
          className="min-w-0"
          value={search.risk ?? ''}
          onChange={(e) => {
            onSearchChange(
              parseUpdateCenterSearch({ ...search, risk: e.target.value }),
            )
          }}
        >
          <option value="">{t('filter.allRisks')}</option>
          {UPDATE_RISKS.map((id) => (
            <option key={id} value={id}>
              {t(`risk.${id}`)}
            </option>
          ))}
        </NativeSelect>
      </label>
      <p role="status" className="text-sm sm:ml-auto">
        <span className="font-medium">
          {t('total.pending', { count: data.pending_total })}
        </span>
        {data.unknown_total > 0 ? (
          <span className="text-muted-foreground">
            {' '}
            {t('total.unknown', { count: data.unknown_total })}
          </span>
        ) : null}
      </p>
    </div>
  )
}

// Oldest class timestamp: the honest "last checked" for the whole page.
function oldestCheck(data: UpdateCenter): string | undefined {
  const stamps = data.classes.flatMap((c) =>
    c.checked_at ? [c.checked_at] : [],
  )
  return stamps.length > 0
    ? stamps.reduce((a, b) => (a < b ? a : b))
    : undefined
}

// Mirrors the loaded filter row plus three class sections so nothing jumps.
function UpdateCenterSkeleton() {
  return (
    <div className="flex flex-col gap-4" aria-hidden="true">
      <Skeleton className="h-12 w-full max-w-md" />
      <Card className="gap-0 py-0">
        {[0, 1, 2].map((n) => (
          <div key={n} className="space-y-3 border-b p-4 last:border-b-0">
            <Skeleton className="h-5 w-40" />
            <Skeleton className="h-10 w-full" />
          </div>
        ))}
      </Card>
    </div>
  )
}

export function UpdateCenterPage({ search, onSearchChange }: Props) {
  const { t } = useTranslation('updateCenter')
  const { t: tUpdates } = useTranslation('updates')
  const query = useUpdateCenter()
  const classes = query.data ? filterClasses(query.data.classes, search) : []
  const filtered = Boolean(search.class ?? search.risk)
  const checkedAt = query.data ? oldestCheck(query.data) : undefined
  const allClear =
    !filtered && query.data !== undefined && query.data.unknown_total === 0
  const checkForUpdates = useCheckForUpdates()
  const [refreshing, setRefreshing] = useState(false)
  const busy = refreshing || query.isFetching
  // aria-disabled keeps keyboard focus on the button while it refreshes.
  const checkNow = () => {
    if (busy) return
    setRefreshing(true)
    void checkForUpdates()
      .then((ok) => {
        if (!ok) {
          toast.add({
            title: tUpdates('status.checkFailedTitle'),
            type: 'error',
          })
        }
        return query.refetch()
      })
      .finally(() => setRefreshing(false))
  }

  return (
    <PageTemplate
      title={t('title')}
      banner={
        <TabPageHeader
          icon={<RestoreGlassIcon size="1.4em" />}
          title={t('title')}
          description={t('subtitle')}
          actions={
            <Button
              size="sm"
              aria-disabled={busy}
              aria-busy={busy}
              onClick={checkNow}
            >
              <RefreshCwGlassIcon
                size="1.4em"
                aria-hidden="true"
                className="motion-safe:data-[busy=true]:animate-spin"
                data-busy={busy}
              />
              {busy ? t('checking') : t('checkNow')}
            </Button>
          }
        />
      }
    >
      <div className="@container mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
        {query.isPending ? (
          <UpdateCenterSkeleton />
        ) : query.isError ? (
          <EmptyState
            kind="error"
            icon={<CircleAlertGlassIcon size="1.4em" />}
            title={t('error.title')}
            description={query.error.message}
            action={
              <Button variant="outline" size="sm" onClick={checkNow}>
                {t('error.retry')}
              </Button>
            }
          />
        ) : (
          <div className="flex flex-col gap-4">
            <Filters
              data={query.data}
              search={search}
              onSearchChange={onSearchChange}
            />
            <BulkApply data={query.data} />
            <Suspense fallback={null}>
              <LanguageFleetSection />
            </Suspense>
            {classes.length === 0 ? (
              <EmptyState
                compact
                icon={
                  allClear ? (
                    <CircleCheckGlassIcon className="size-6 text-tone-success" />
                  ) : (
                    <RestoreGlassIcon className="size-6" />
                  )
                }
                title={allClear ? t('upToDate.title') : t('empty.title')}
                description={
                  allClear
                    ? checkedAt
                      ? t('upToDate.checked', {
                          when: formatRelative(checkedAt),
                        })
                      : t('upToDate.description')
                    : query.data.unknown_total > 0
                      ? t('empty.unchecked')
                      : t('empty.description')
                }
                action={
                  filtered ? (
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        onSearchChange({})
                      }}
                    >
                      {t('empty.clear')}
                    </Button>
                  ) : (
                    <div className="flex items-center gap-3">
                      <Button
                        variant="outline"
                        size="sm"
                        aria-disabled={busy}
                        onClick={checkNow}
                      >
                        {t('checkNow')}
                      </Button>
                      <HelpLink
                        path="/update-center"
                        label={t('learnMore')}
                        variant="inline"
                      />
                    </div>
                  )
                }
              />
            ) : (
              <Card className="gap-0 py-0">
                {classes.map((c) => (
                  <UpdateClassSection key={c.class} data={c} />
                ))}
              </Card>
            )}
          </div>
        )}
        <Suspense fallback={null}>
          <AppStopsSection />
        </Suspense>
      </div>
    </PageTemplate>
  )
}

// ref: bae494950b82
