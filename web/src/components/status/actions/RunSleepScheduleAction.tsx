import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '@/hooks/useAbilities'
import {
  useRunSleepSchedule,
  useSleepSchedules,
} from '@/queries/sleepSchedules'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RunSleepScheduleAction({ feed }: FixActionProps) {
  const id = feed.params?.schedule_id
  return useAbilities().can('deploy') && id ? (
    <RunAgain id={id} name={feed.subject} />
  ) : null
}

function RunAgain({ id, name }: Readonly<{ id: string; name: string }>) {
  const { t } = useTranslation('statusFix')
  const schedules = useSleepSchedules()
  const run = useRunSleepSchedule()
  const refresh = useRefreshFeed()
  const [confirming, setConfirming] = useState(false)
  // The last result starts with the action that failed, "sleep" or "wake".
  const action = schedules.data
    ?.find((s) => s.id === id)
    ?.last_result?.match(/^(?:run now: )?(sleep|wake) /)?.[1] as
    'sleep' | 'wake' | undefined
  const runNow = (next: 'sleep' | 'wake') => {
    run.mutate(
      { id, action: next },
      {
        onSuccess: () => {
          setConfirming(false)
          refresh()
        },
      },
    )
  }
  return (
    <>
      {action ? (
        <Button
          size="sm"
          disabled={run.isPending}
          aria-label={t('sleepRun.label', { name })}
          onClick={() => {
            // Sleep stops apps, so it is confirmed first; wake is harmless.
            if (action === 'sleep') setConfirming(true)
            else runNow(action)
          }}
        >
          {t('sleepRun.button')}
        </Button>
      ) : null}
      {confirming ? (
        <ConfirmDialog
          open
          onOpenChange={(next) => {
            if (!next) setConfirming(false)
          }}
          title={t('sleepRun.title', { name })}
          description={t('sleepRun.description')}
          confirmLabel={t('sleepRun.button')}
          pending={run.isPending}
          error={run.error?.message}
          onConfirm={() => {
            runNow('sleep')
          }}
        />
      ) : null}
      <ActionError error={schedules.error ?? run.error} />
    </>
  )
}

// ref: 0b4752c3d555
