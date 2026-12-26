import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { InfoTip } from '@/components/kit'
import { formatAbsoluteTime, formatRelativeTime } from '@/lib/relativeTime'
import { splitSentence } from '@/lib/splitSentence'
import type { AutoStatus } from '@/queries/upgradeSchedule'

export function FactRow({
  label,
  title,
  children,
}: {
  label: string
  title?: string
  children: ReactNode
}) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd title={title} className="text-sm break-words">
        {children}
      </dd>
    </div>
  )
}

/** AutoUpdateStatus is the fact grid of the automatic updates panel: last check, last result and what looks off. */
export function AutoUpdateStatus({
  status,
  checkedAt,
  children,
}: {
  status?: AutoStatus
  /** Last check of any kind, used until the scheduler has run its own. */
  checkedAt?: string | null
  /** Extra rows shown first. */
  children?: ReactNode
}) {
  const { t } = useTranslation('updates')
  const lastCheck = status?.last_check_at || checkedAt
  const unpinned = splitSentence(t('autoStatus.unpinned'))
  const result = status?.last_result
    ? t(`autoStatus.result.${status.last_result}`, {
        defaultValue: status.last_result,
      })
    : null

  const listAgeHours =
    status?.last_good_list_at && status.list_age_seconds !== undefined
      ? Math.floor(status.list_age_seconds / 3600)
      : null
  // Only worth a row once the list is stale or came from the fallback source.
  const showList =
    listAgeHours !== null &&
    ((status?.check_failures ?? 0) > 0 || status?.list_source === 'fallback')

  return (
    <div className="space-y-2.5">
      <dl className="grid grid-cols-2 gap-x-4 gap-y-2.5">
        {children}
        <FactRow
          label={t('autoStatus.lastCheck')}
          title={lastCheck ? formatAbsoluteTime(lastCheck) : undefined}
        >
          {lastCheck
            ? formatRelativeTime(lastCheck)
            : t('selfUpgrade.summary.never')}
        </FactRow>
        {status && status.check_failures > 0 ? (
          <FactRow label={t('autoStatus.failures')}>
            {String(status.check_failures)}
          </FactRow>
        ) : null}
        {showList ? (
          <FactRow label={t('autoStatus.lastGoodList')}>
            {[
              t('autoStatus.listAge', { hours: listAgeHours }),
              status?.list_source === 'fallback'
                ? t('autoStatus.listSourceFallback')
                : null,
            ]
              .filter(Boolean)
              .join(', ')}
          </FactRow>
        ) : null}
        {status?.next_check_at ? (
          <FactRow
            label={t('autoStatus.nextTry')}
            title={formatAbsoluteTime(status.next_check_at)}
          >
            {formatRelativeTime(status.next_check_at)}
          </FactRow>
        ) : null}
        {result ? (
          <FactRow
            label={t('autoStatus.lastResult')}
            title={
              status?.last_result_at
                ? formatAbsoluteTime(status.last_result_at)
                : undefined
            }
          >
            {[
              result,
              status?.last_result_at
                ? formatRelativeTime(status.last_result_at)
                : null,
              status?.last_result_reason,
            ]
              .filter(Boolean)
              .join(', ')}
          </FactRow>
        ) : null}
      </dl>
      {status?.signature_pinned === false ? (
        <p className="text-xs text-muted-foreground">
          {unpinned.lead}{' '}
          {unpinned.rest ? <InfoTip compact>{unpinned.rest}</InfoTip> : null}
        </p>
      ) : null}
    </div>
  )
}
