import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { deployAttemptsQueryOptions } from '../../queries/deployAttempts'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import type { DeployAttempt } from '../../types/deployAttempt'
import { FixButton } from '../settingsKit/FixButton'

const WAIT_SETTING = 'deploy.rollout_allowance_seconds'
const POLL_MS = 3_000
const UNFINISHED = new Set(['running', 'queued', 'pending'])

function finished(attempt: DeployAttempt): boolean {
  if (attempt.outcome) return attempt.outcome !== 'in_progress'
  return !UNFINISHED.has(attempt.status)
}

/** Restart that stays "checking" only until its own rollout ends. */
export function RestartFix({
  app,
  onRestart,
}: Readonly<{ app: string; onRestart: () => Promise<unknown> }>) {
  const { t } = useTranslation('settingsKit')
  // Attempt ids seen before the click, so browser clock skew does not matter.
  const [before, setBefore] = useState<ReadonlySet<string> | null>(null)
  const ours = (a: DeployAttempt) =>
    before !== null && a.source === 'restart' && !before.has(a.id)
  const options = deployAttemptsQueryOptions(app)
  const { data: attempts, refetch } = useQuery({
    ...options,
    refetchInterval: (query) =>
      before !== null && !query.state.data?.some((a) => ours(a) && finished(a))
        ? POLL_MS
        : false,
  })
  const { data: settings } = useRuntimeSettings([WAIT_SETTING])
  const seconds = Number(
    settings?.settings.find((s) => s.key === WAIT_SETTING)?.value ?? 0,
  )
  return (
    <FixButton
      label={t('healthPage.action.restart')}
      effect={t('healthPage.action.restartEffect')}
      active
      settled={Boolean(attempts?.some((a) => ours(a) && finished(a)))}
      timeoutMs={seconds * 1000}
      onFix={async () => {
        const current = attempts ?? (await refetch()).data ?? []
        setBefore(new Set(current.map((a) => a.id)))
        try {
          await onRestart()
        } catch (err) {
          setBefore(null)
          throw err
        }
      }}
    />
  )
}

// ref: af2e4438e511
