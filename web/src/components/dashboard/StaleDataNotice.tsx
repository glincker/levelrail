import { useSyncExternalStore } from 'react'
import { CircleAlertGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import {
  getConnectionSnapshot,
  subscribeConnection,
} from '../../lib/connectionStore'
import { formatAbsolute } from '../../lib/dateFormat'

interface QueryAge {
  isError: boolean
  data: unknown
  dataUpdatedAt: number
}

/** Says how old the numbers are when they cannot be refreshed and the last known ones stay up. */
export function StaleDataNotice({ queries }: { queries: QueryAge[] }) {
  const { t } = useTranslation('dashboard')
  // Offline pauses retries, so the queries alone never report the failure.
  const { offline } = useSyncExternalStore(
    subscribeConnection,
    getConnectionSnapshot,
    getConnectionSnapshot,
  )
  const stale = queries.filter(
    (q) => (q.isError || offline) && q.data !== undefined,
  )
  if (stale.length === 0) return null
  const oldest = new Date(Math.min(...stale.map((q) => q.dataUpdatedAt)))
  return (
    <p
      role="status"
      className="flex items-center gap-1.5 text-xs text-muted-foreground"
    >
      <CircleAlertGlassIcon aria-hidden="true" className="size-4 shrink-0" />
      {t('staleData.showing', { time: formatAbsolute(oldest) })}
    </p>
  )
}

// ref: 821b58e4b13e
