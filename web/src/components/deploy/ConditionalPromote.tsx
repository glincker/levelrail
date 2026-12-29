import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useMinuteNow } from '../../hooks/useMinuteNow'
import { ApiError, readErrorMessage } from '@/lib/apiError'
import { defaultScheduleWhen, validateScheduleAt } from '@/lib/scheduleAt'
import { scheduledDeployKeys } from '@/queries/scheduledDeploys'
import { randomId } from '../../lib/randomId'

const DEFAULT_HEALTHY_MINUTES = 60

export function ConditionalPromote({
  appName,
  to,
  target,
  confirm,
  needsConfirm,
}: {
  appName: string
  to: string
  target: string
  confirm: boolean
  needsConfirm: boolean
}) {
  const t = useUntypedNamespaceT('conditionalPromote')
  const queryClient = useQueryClient()
  const now = useMinuteNow()
  const [when, setWhen] = useState(() => defaultScheduleWhen(Date.now()))
  const [minutes, setMinutes] = useState(DEFAULT_HEALTHY_MINUTES)
  const at = validateScheduleAt(when, now)
  const schedule = useMutation<unknown, ApiError, void>({
    mutationFn: async () => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/promote/conditional`,
        {
          method: 'POST',
          headers: {
            'Content-Type': 'application/json',
            'Idempotency-Key': randomId(),
          },
          body: JSON.stringify({
            to,
            target,
            run_at: at.iso,
            healthy_minutes: minutes,
            confirm,
          }),
        },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `schedule failed: ${res.status}`),
        )
      }
      return (await res.json()) as unknown
    },
    onSuccess: () =>
      queryClient.invalidateQueries({
        queryKey: scheduledDeployKeys.list(target),
      }),
  })

  return (
    <details className="text-sm">
      <summary className="cursor-pointer font-medium">{t('title')}</summary>
      <div className="mt-2 flex flex-wrap items-end gap-2">
        <label className="space-y-1">
          <span className="block">{t('when')}</span>
          <Input
            type="datetime-local"
            value={when}
            onChange={(e) => {
              setWhen(e.target.value)
            }}
          />
        </label>
        <label className="space-y-1">
          <span className="block">{t('healthy')}</span>
          <Input
            type="number"
            min={0}
            max={10080}
            value={minutes}
            onChange={(e) => {
              setMinutes(Number(e.target.value))
            }}
          />
        </label>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={
            at.error !== null ||
            (needsConfirm && !confirm) ||
            schedule.isPending
          }
          onClick={() => {
            schedule.mutate()
          }}
        >
          {t('submit')}
        </Button>
      </div>
      <div aria-live="polite">
        {at.error === 'past' ? (
          <p className="text-destructive">{t('past')}</p>
        ) : null}
        {schedule.isSuccess ? <p>{t('done')}</p> : null}
        {schedule.isError ? (
          <p className="text-destructive">{schedule.error.message}</p>
        ) : null}
      </div>
    </details>
  )
}

// ref: 59b1e9cde0d8
