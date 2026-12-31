import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { GaugeGlassIcon } from '@thesvg/ui-react'
import type { SlowQueryGroup } from '../types/slowQueries'
import { EmptyState } from './ui/empty-state'
import { ResponsiveTable, type ResponsiveColumn } from './ui/responsive-table'
import { formatNumber } from '@/lib/formatDate'

export function SlowQueryGroupsTable({
  databaseName,
  groups,
}: {
  databaseName: string
  groups: SlowQueryGroup[]
}) {
  const { t } = useTranslation('databases')
  if (groups.length === 0) {
    return (
      <EmptyState
        icon={<GaugeGlassIcon className="size-6" />}
        title={t('slowQueries.noGroups')}
      />
    )
  }
  const ms = (value: number) =>
    `${formatNumber(value, { maximumFractionDigits: 2 })} ms`
  const columns: ResponsiveColumn<SlowQueryGroup>[] = [
    {
      id: 'count',
      header: t('slowQueries.count'),
      cell: (g) => formatNumber(g.count),
    },
    {
      id: 'total',
      header: t('slowQueries.totalMs'),
      cell: (g) => ms(g.total_ms),
    },
    { id: 'max', header: t('slowQueries.maxMs'), cell: (g) => ms(g.max_ms) },
    {
      id: 'query',
      header: t('slowQueries.query'),
      primary: true,
      cell: (g) => (
        <div className="space-y-1">
          <span className="block font-mono text-xs break-words whitespace-pre-wrap">
            {g.query}
          </span>
          <Link
            to="/databases/$name/console"
            params={{ name: databaseName }}
            search={{ sql: g.query }}
            className="text-xs text-primary underline-offset-4 hover:underline"
          >
            {t('slowQueries.openInConsole')}
          </Link>
        </div>
      ),
    },
  ]
  return (
    <ResponsiveTable
      rows={groups}
      columns={columns}
      getRowId={(g) => g.query}
      ariaLabel={t('slowQueries.tableLabel')}
      scrollHeightClass="max-h-[60vh]"
    />
  )
}

// ref: 4d69f1b2b22c
