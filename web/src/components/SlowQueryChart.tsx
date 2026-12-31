import { useTranslation } from 'react-i18next'
import type { SlowQueryEntry } from '../types/slowQueries'
import { Sparkline } from './kit/Sparkline'
import { formatNumber } from '@/lib/formatDate'

export function SlowQueryChart({
  entries,
}: {
  entries: readonly SlowQueryEntry[]
}) {
  const { t } = useTranslation('databases')
  if (entries.length < 2) return null
  const values = [...entries]
    .sort((a, b) => Date.parse(a.timestamp) - Date.parse(b.timestamp))
    .map((e) => e.duration_ms)
  const max = formatNumber(Math.max(...values), { maximumFractionDigits: 2 })
  return (
    <figure className="mb-3 px-1">
      <Sparkline
        values={values}
        width="fill"
        height={48}
        fill
        ariaLabel={t('slowQueries.trendLabel', { n: values.length, max })}
      />
      <figcaption className="mt-1 text-xs text-muted-foreground">
        {t('slowQueries.trendCaption', { max })}
      </figcaption>
    </figure>
  )
}
