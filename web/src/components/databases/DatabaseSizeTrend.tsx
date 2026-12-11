import { useTranslation } from 'react-i18next'
import { Sparkline } from '@/components/kit'
import { growthRows } from '@/lib/databaseGrowth'
import { formatSize } from '@/lib/format'
import { useDatabaseGrowth } from '../../queries/databaseGrowth'
import type { DatabaseListEntry } from '../../types/databaseDetail'

const ENGINES = new Set(['postgres', 'mysql', 'mariadb'])
const STALE_MS = 5 * 60 * 1000

const NONE = <span className="text-xs text-muted-foreground">-</span>

function Trend({ name }: { name: string }) {
  const { t } = useTranslation('databases')
  // Growth needs sensitive read access; without it the cell stays a dash.
  const { data } = useDatabaseGrowth(name, 7, {
    retry: false,
    staleTime: STALE_MS,
  })
  const totals = growthRows(data?.series ?? []).map(
    (r) => (r.primary ?? 0) + (r.secondary ?? 0),
  )
  const first = totals[0]
  const last = totals[totals.length - 1]
  if (first === undefined || last === undefined) return NONE
  const delta = last - first
  const change = `${delta < 0 ? '-' : '+'}${formatSize(Math.abs(delta))}`
  return (
    <span className="flex flex-col gap-0.5">
      <span className="flex items-center gap-2">
        <span className="font-mono text-xs">{formatSize(last)}</span>
        {totals.length > 1 ? (
          <Sparkline
            values={totals}
            width={44}
            height={16}
            ariaLabel={t('list.sizeTrend', { name })}
          />
        ) : null}
      </span>
      {totals.length > 1 ? (
        <span className="text-xs text-muted-foreground">
          {t('list.sizeChange', { change })}
        </span>
      ) : null}
    </span>
  )
}

// Only engines with stored growth samples are asked; the rest show a dash.
export function DatabaseSizeTrend({
  database,
}: {
  database: DatabaseListEntry
}) {
  if (
    database.external ||
    database.provision_state ||
    !ENGINES.has(database.engine)
  ) {
    return NONE
  }
  return <Trend name={database.name} />
}

// ref: 900a187a52a2
