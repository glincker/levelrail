import { useTranslation } from 'react-i18next'
import { RotateCwGlassIcon } from '@thesvg/ui-react'
import { StatusPill } from '@/components/kit'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import { useFollowInvocation } from '../../queries/functionAsync'
import {
  useRetryInvocation,
  type FunctionInvocation,
} from '../../queries/functionTriggers'

const TONES = {
  queued: 'neutral',
  running: 'info',
  done: 'success',
  dead: 'danger',
} as const

export default function AsyncCallStatus({
  name,
  call,
}: Readonly<{ name: string; call: FunctionInvocation }>) {
  const { t } = useTranslation('functions')
  const follow = useFollowInvocation(name, call.id)
  const retry = useRetryInvocation()
  const inv = follow.data ?? call
  const status = inv.status in TONES ? (inv.status as keyof typeof TONES) : null

  return (
    <section
      className="space-y-2 rounded-lg border p-4"
      aria-label={t('console.async.title')}
    >
      {follow.data === null ? (
        <p className="text-sm text-muted-foreground">
          {t('console.async.gone')}
        </p>
      ) : (
        <>
          <div
            className="flex flex-wrap items-center gap-x-3 gap-y-2 text-sm"
            role="status"
          >
            <StatusPill
              tone={status ? TONES[status] : 'neutral'}
              label={status ? t(`console.async.${status}`) : inv.status}
            />
            <span className="tabular-nums">
              {t('console.async.attempts', {
                attempts: inv.attempts,
                max: inv.max_attempts,
              })}
            </span>
            {inv.last_status_code ? (
              <span className="tabular-nums text-muted-foreground">
                {t('console.async.lastStatus', { code: inv.last_status_code })}
              </span>
            ) : null}
            {status === 'queued' && inv.attempts > 0 ? (
              <span className="text-muted-foreground">
                {t('console.async.next', {
                  date: formatDateTime(inv.next_attempt_at),
                })}
              </span>
            ) : null}
          </div>
          {inv.last_error ? (
            <p className="text-xs break-words text-destructive">
              {inv.last_error}
            </p>
          ) : null}
        </>
      )}
      <code className="block text-xs break-all text-muted-foreground">
        {call.id}
      </code>
      {follow.error ? (
        <p role="alert" className="text-sm text-destructive">
          {follow.error.message}
        </p>
      ) : null}
      {status === 'dead' && follow.data ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={retry.isPending}
          onClick={() => {
            retry.mutate(call.id, {
              onError: (err) => {
                toast.add({ title: err.message, type: 'error' })
              },
            })
          }}
        >
          <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
          {t('console.async.retry')}
        </Button>
      ) : null}
    </section>
  )
}

// ref: a33bcafb904d
