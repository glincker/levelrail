import { Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import { MoonGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'
import { isAsleepStatus } from '../../lib/appStatus'
import { statusTone } from '../../lib/dashboardApps'
import type { AppListEntry } from '../../types/appDetail'
import { AsleepFor } from '../AsleepFor'
import { RolloutPill } from './RolloutPill'
import { statusText } from '../../lib/statusText'

/** AsleepStatus is the one way a list shows a sleeping app: moon, info tone, and since when. */
export function AsleepStatus({
  since,
  className,
}: Readonly<{ since?: string; className?: string }>) {
  const { t } = useTranslation('appRows')
  const label = t('status.asleep')
  return (
    <span
      className={cn(
        'inline-flex min-w-0 items-center gap-1 text-xs font-medium whitespace-nowrap',
        TONE.info.text,
        className,
      )}
    >
      <MoonGlassIcon className="size-4 shrink-0" aria-hidden="true" />
      <Suspense fallback={label}>
        {since ? <AsleepFor since={since} /> : label}
      </Suspense>
    </span>
  )
}

/** AppStatusText is the dot and label of a home page row, or the asleep state. */
export function AppStatusText({
  app,
  className,
}: Readonly<{ app: AppListEntry; className?: string }>) {
  useTranslation('statusText', { useSuspense: false })
  if (isAsleepStatus(app.status)) {
    return (
      <AsleepStatus
        since={app.sleep?.since}
        className={cn('shrink-0', className)}
      />
    )
  }
  const tone = TONE[statusTone(app.status)]
  return (
    <span
      className={cn(
        'inline-flex shrink-0 items-center gap-1.5 text-xs font-medium',
        tone.text,
        className,
      )}
    >
      <span
        aria-hidden="true"
        className={cn('size-2 rounded-full', tone.solid)}
      />
      {statusText(app.status.label)}
      <RolloutPill rollout={app.summary?.rollout} />
    </span>
  )
}

// ref: 428a0aa2dc08
