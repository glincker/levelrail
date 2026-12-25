import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import {
  useAppSleepActions,
  type AppSleep,
  type SleepSuggestion,
} from '../../queries/appSleep'
import { wakeHoldText } from './sleepSummary'

export interface SleepCta {
  label: string
  /** What the click does, for the tooltip. */
  hint: string
  pending: boolean
  disabled: boolean
  run: () => void
}

/** suggestedMinutes keeps the server's suggestion inside the server's own limits. */
export function suggestedMinutes(
  sleep: AppSleep,
  suggestion: SleepSuggestion | null,
): number {
  const { min_minutes, max_minutes, default_minutes } = sleep.idle_limits
  const wanted = suggestion?.idle_minutes ?? default_minutes
  return Math.min(max_minutes, Math.max(min_minutes, wanted))
}

/** useSleepCta is the one next action: wake, sleep now or turn on. */
export function useSleepCta(
  appName: string,
  sleep: AppSleep,
  suggestion: SleepSuggestion | null,
): SleepCta {
  const { t } = useTranslation('sleepHistory')
  const { t: td } = useTranslation('deploys')
  const { setIdle, wake, sleepNow } = useAppSleepActions(appName)
  const onError = (error: Error) =>
    toast.add({
      title: t('page.cta.error'),
      description: error.message,
      type: 'error',
    })

  if (sleep.sleeping) {
    return {
      label: td('appSleep.wakeNow'),
      hint: sleep.wake_hold
        ? wakeHoldText(t, sleep.wake_hold)
        : t('page.cta.wakeHint'),
      pending: wake.isPending,
      disabled: sleep.wake_hold !== undefined,
      run: () => wake.mutate(undefined, { onError }),
    }
  }
  if (sleep.enabled) {
    return {
      label: td('appSleep.sleepNow'),
      hint: t('page.cta.nowHint'),
      pending: sleepNow.isPending,
      disabled: !sleep.eligible,
      run: () => sleepNow.mutate(undefined, { onError }),
    }
  }
  const minutes = suggestedMinutes(sleep, suggestion)
  return {
    label: t('page.cta.turnOn', { minutes }),
    hint: t('page.cta.turnOnHint', { minutes }),
    pending: setIdle.isPending,
    disabled: !sleep.eligible,
    run: () => setIdle.mutate({ idle_minutes: minutes }, { onError }),
  }
}

// ref: 2a9144f39bea
