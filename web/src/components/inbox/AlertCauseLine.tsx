import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { RocketIcon } from '@thesvg/ui-react'
import { alertCause } from '../../lib/alertCause'
import { formatAge } from '../../lib/format'
import type { InboxEntry } from '../../lib/inboxEntries'
import { fetchDeployAttemptsCoalesced } from '../../queries/deployAttemptsBatch'
import { entryApp, isFiringAlert } from './alertScope'
import { TruncatedText } from '@/components/ui/TruncatedText'

const CAUSE_STALE_MS = 60_000

/** One muted line naming the deploy a firing app alert started after; fetched only for firing app alerts. */
export function AlertCauseLine({ entry }: Readonly<{ entry: InboxEntry }>) {
  const { t } = useTranslation('inbox')
  const app = isFiringAlert(entry) ? entryApp(entry) : null
  const eligible = !!app && !app.includes(':') && !!entry.at
  // Coalesced batch read: all rows mounted in one tick share a single request.
  const { data } = useQuery({
    queryKey: ['alertCause', app],
    queryFn: () => fetchDeployAttemptsCoalesced(app ?? ''),
    enabled: eligible,
    staleTime: CAUSE_STALE_MS,
    retry: false,
  })
  const cause = alertCause(entry, data)
  if (!cause) return null
  return (
    <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
      <RocketIcon className="size-3.5 shrink-0" aria-hidden="true" />
      <TruncatedText
        as="span"
        text={t('page.row.causeAfterDeploy', {
          ref: cause.ref,
          age: formatAge(cause.finishedAt),
        })}
        className="min-w-0 truncate"
      />
    </p>
  )
}

// ref: 2f764a1e4c6e
