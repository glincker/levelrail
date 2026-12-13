import { useTranslation } from 'react-i18next'
import type { QuotaResource, QuotaResourceKey } from '../../queries/quotas'

const BYTES_PER_MB = 1 << 20
const NANO_PER_CORE = 1_000_000_000

// Older servers send no headroom, and unlimited rows already say "no limit".
export function QuotaHeadroomNote({
  q,
  k,
}: {
  q: QuotaResource
  k: QuotaResourceKey
}) {
  const { t } = useTranslation('quotaHeadroom')
  const row = q.headroom?.find((h) => h.resource === k)
  if (row === undefined || row.unlimited) return null
  let text: string
  if (row.left <= 0) text = t('none')
  else if (k === 'memory')
    text = t('memory', { amount: Math.floor(row.left / BYTES_PER_MB) })
  else if (k === 'cpu')
    text = t('cpu', {
      amount: Math.round((row.left / NANO_PER_CORE) * 100) / 100,
    })
  else text = t('room', { count: row.left })
  return (
    <span
      className="text-xs font-medium text-foreground"
      data-testid={`quota-headroom-${k}`}
    >
      {text}
    </span>
  )
}

// ref: b97675da7c64
