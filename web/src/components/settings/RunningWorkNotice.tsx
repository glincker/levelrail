import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ClockGlassIcon } from '@thesvg/ui-react'
import { Button } from '../ui/button'
import { toast } from '../ui/toast'
import { formatRelative } from '@/components/kit/formatRelative'
import { updatesKeys } from '../../queries/updates'
import {
  runningWorkQueryOptions,
  useUpgradeAnyway,
  type RunningWork,
} from '../../queries/runningWork'
import type { SelfUpgradePlan } from '../../queries/selfUpgrade'
import { useCreateSchedule } from '../../queries/upgradeSchedule'
import { useNow } from '../../hooks/useNow'
import { UpgradeConfirmDialog } from './UpgradeConfirmDialog'

function WorkList({ work }: { work: RunningWork }) {
  const { t } = useTranslation('runningWork')
  const now = useNow(30_000)
  return (
    <ul className="space-y-1 text-sm">
      {(work.items ?? []).map((item) => (
        <li
          key={`${item.kind}:${item.name}:${item.started_at}`}
          className="break-words"
        >
          {t(item.resumes ? 'resumes' : 'item', {
            kind: t(`kind.${item.kind}`),
            name: item.name,
            since: formatRelative(item.started_at, now),
          })}
        </li>
      ))}
      {work.hidden > 0 ? <li>{t('hidden', { count: work.hidden })}</li> : null}
    </ul>
  )
}

// RunningWorkNotice names what a restart would end and offers to wait for it
// or to cut it off. Both ask for a confirmation of the shown version.
export default function RunningWorkNotice({
  plan,
  scheduled,
  skipBackup,
}: {
  plan: SelfUpgradePlan
  scheduled: boolean
  skipBackup: boolean
}) {
  const { t } = useTranslation('runningWork')
  const queryClient = useQueryClient()
  const work = useQuery(runningWorkQueryOptions())
  const wait = useCreateSchedule()
  const anyway = useUpgradeAnyway()
  const [mode, setMode] = useState<'idle' | 'anyway' | null>(null)
  // The keys are fixed when the dialog opens, so work that starts later asks again.
  const [shown, setShown] = useState<RunningWork | null>(null)

  const data = work.data
  if (!data || (data.keys ?? []).length === 0) return null

  const open = (next: 'idle' | 'anyway') => {
    wait.reset()
    anyway.reset()
    setShown(data)
    setMode(next)
  }
  const done = (message: string) => {
    setMode(null)
    toast.add({ title: message, type: 'success' })
    void queryClient.invalidateQueries({ queryKey: updatesKeys.all })
  }
  const confirm = (ack: string[]) => {
    if (mode === 'idle') {
      wait.mutate(
        {
          target: plan.target_version,
          ack,
          acknowledge_major: true,
          when_idle: true,
        },
        { onSuccess: () => done(t('waitingStarted')) },
      )
      return
    }
    anyway.mutate(
      {
        target: plan.target_version,
        ack,
        cut_off: shown?.keys ?? [],
        ...(skipBackup ? { skip_backup: true } : {}),
      },
      {
        onSuccess: () => done(t('started')),
        onError: () => {
          void work.refetch().then((r) => setShown(r.data ?? null))
        },
      },
    )
  }
  const error = mode === 'idle' ? wait.error : anyway.error

  return (
    <div
      role="status"
      className="space-y-2 rounded-xl border border-tone-warning-border bg-tone-warning-soft px-3 py-2"
    >
      <p className="flex items-center gap-2 text-sm font-medium">
        <ClockGlassIcon aria-hidden className="size-5 shrink-0" />
        {t('title')}
      </p>
      <WorkList work={data} />
      <div className="flex flex-wrap gap-2">
        {scheduled ? null : (
          <Button type="button" size="sm" onClick={() => open('idle')}>
            {t('whenDone')}
          </Button>
        )}
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => open('anyway')}
        >
          {t('anyway')}
        </Button>
      </div>
      <UpgradeConfirmDialog
        open={mode !== null}
        onOpenChange={(next) => {
          if (!next) setMode(null)
        }}
        plan={plan}
        skipBackup={mode === 'anyway' && skipBackup}
        pending={wait.isPending || anyway.isPending}
        error={error?.message}
        confirmLabel={mode === 'idle' ? t('confirmWhenDone') : t('anyway')}
        notice={
          mode !== null && shown ? (
            <div className="space-y-2">
              <p className="font-medium">
                {t(mode === 'idle' ? 'waitExplain' : 'cutOffExplain')}
              </p>
              <WorkList work={shown} />
            </div>
          ) : null
        }
        onConfirm={confirm}
      />
    </div>
  )
}

// ref: 6c4306a23a6f
