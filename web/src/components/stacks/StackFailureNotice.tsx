import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  stackHistoryQueryOptions,
  stackQueryOptions,
  stackRevisionQueryOptions,
} from '../../queries/stacks'
import { RollbackDialog } from './StackDialogs'
import { revisionFailure, type RevisionFailure } from './revisionFailure'

export function FailureReasons({
  failure,
}: Readonly<{ failure: RevisionFailure }>) {
  const { t } = useTranslation('stacks')
  return (
    <div className="space-y-0.5 text-xs break-words text-destructive">
      {failure.rejectedBy !== undefined ? (
        <p>
          {failure.reason
            ? t('failure.rejectedReason', {
                name: failure.rejectedBy,
                reason: failure.reason,
              })
            : t('failure.rejected', { name: failure.rejectedBy })}
        </p>
      ) : null}
      {failure.superseded ? <p>{t('failure.superseded')}</p> : null}
      {failure.error ? <p>{failure.error}</p> : null}
      {failure.items.length > 0 ? (
        <ul className="space-y-0.5">
          {failure.items.map((r) => (
            <li key={`${r.kind ?? ''}/${r.scope ?? ''}/${r.name ?? ''}`}>
              {t('revision.resultFailedItem', {
                kind: r.kind ?? '',
                name: r.name ?? '',
                reason: r.error ?? t('revision.resultNoReason'),
              })}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

// Says why the newest revision failed without making the reader open it.
export function LatestFailureNotice({
  name,
  revision,
  onView,
}: Readonly<{ name: string; revision: number; onView: () => void }>) {
  const { t } = useTranslation('stacks')
  const { data } = useQuery(stackRevisionQueryOptions(name, revision))
  const stack = useQuery(stackQueryOptions(name)).data
  const history = useQuery(stackHistoryQueryOptions(name)).data
  const [rollbackRev, setRollbackRev] = useState<number | null>(null)
  const failure = revisionFailure(data?.result)
  // A pinned or locked stack refuses a rollback, so the button is not offered.
  const lastGood =
    stack && !stack.pinned_revision && !stack.lock
      ? Math.max(
          0,
          ...(history?.revisions ?? [])
            .filter((r) => r.status === 'applied' && r.number < revision)
            .map((r) => r.number),
        )
      : 0
  if (!failure) return null
  return (
    <section
      className="space-y-1.5 rounded-lg border border-destructive/40 bg-destructive/5 px-3 py-2"
      aria-label={t('failure.title', { number: revision })}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">
          {t('failure.title', { number: revision })}
        </h3>
        <div className="flex flex-wrap gap-2">
          {lastGood > 0 ? (
            <Button
              type="button"
              size="sm"
              onClick={() => {
                setRollbackRev(lastGood)
              }}
            >
              {t('actions.rollbackRev', { number: lastGood })}
            </Button>
          ) : null}
          <Button type="button" variant="outline" size="sm" onClick={onView}>
            {t('failure.view')}
          </Button>
        </div>
      </div>
      <FailureReasons failure={failure} />
      <RollbackDialog
        name={name}
        revision={rollbackRev}
        onClose={() => {
          setRollbackRev(null)
        }}
      />
    </section>
  )
}

// ref: e3557ba7f06c
