import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, RestoreGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { SkeletonList } from '@/components/kit'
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

interface Props {
  search: UpdateCenterSearch
  onSearchChange: (next: UpdateCenterSearch) => void
}

const SELECT_CLASS =
  'h-9 min-w-0 rounded-md border border-input bg-background px-2 text-sm text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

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
        <select
          className={SELECT_CLASS}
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
        </select>
      </label>
      <label className="flex min-w-0 flex-1 flex-col gap-1 text-xs text-muted-foreground sm:flex-none">
        {t('filter.risk')}
        <select
          className={SELECT_CLASS}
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
        </select>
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

export function UpdateCenterPage({ search, onSearchChange }: Props) {
  const { t } = useTranslation('updateCenter')
  const query = useUpdateCenter()
  const classes = query.data ? filterClasses(query.data.classes, search) : []

  return (
    <PageTemplate title={t('title')} description={t('subtitle')} width="wide">
      {query.isPending ? (
        <SkeletonList rows={6} />
      ) : query.isError ? (
        <EmptyState
          icon={
            <CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />
          }
          title={t('error.title')}
          description={query.error.message}
          action={
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                void query.refetch()
              }}
            >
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
          {classes.length === 0 ? (
            <EmptyState
              compact
              icon={<RestoreGlassIcon className="size-6" />}
              title={t('empty.title')}
              description={
                query.data.unknown_total > 0
                  ? t('empty.unchecked')
                  : t('empty.description')
              }
              action={
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    onSearchChange({})
                  }}
                >
                  {t('empty.clear')}
                </Button>
              }
            />
          ) : (
            <div className="overflow-hidden rounded-lg border bg-card">
              {classes.map((c) => (
                <UpdateClassSection key={c.class} data={c} />
              ))}
            </div>
          )}
        </div>
      )}
    </PageTemplate>
  )
}

// ref: bae494950b82
