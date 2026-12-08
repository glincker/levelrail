import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import type { AppHealthScore, HealthScoreStatus } from '../../types/healthScore'
import { InfoTip } from '../kit/InfoTip'
import { TONE, type Tone } from '../kit/tone'
import { CategoryLink } from './CategoryLink'

const CHECK_TONE: Record<HealthScoreStatus, Tone> = {
  pass: 'success',
  warn: 'warning',
  fail: 'danger',
}

const RANK: Record<HealthScoreStatus, number> = { fail: 0, warn: 1, pass: 2 }

/** The readiness areas as a dot bar, problems first, each with its way in. */
export function HealthChecks({
  app,
  score,
}: Readonly<{ app: string; score?: AppHealthScore }>) {
  const { t } = useTranslation('appPages')
  const checks = [...(score?.categories ?? [])].sort(
    (a, b) => RANK[a.status] - RANK[b.status],
  )
  if (checks.length === 0) return null
  return (
    <section
      aria-label={t('health.categories')}
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <h2 className="flex items-center gap-1.5 text-sm font-semibold">
        {t('health.score')}
        <InfoTip>{t('health.scoreTip')}</InfoTip>
      </h2>
      <div className="flex gap-1" aria-hidden="true">
        {checks.map((c) => (
          <span
            key={c.key}
            className={cn(
              'h-2 flex-1 rounded-full',
              TONE[CHECK_TONE[c.status]].solid,
            )}
          />
        ))}
      </div>
      <ul className="grid gap-x-4 gap-y-2 sm:grid-cols-2">
        {checks.map((c) => (
          <li key={c.key} className="flex min-w-0 items-center gap-2 text-sm">
            <span
              aria-hidden="true"
              className={cn(
                'size-2 shrink-0 rounded-full',
                TONE[CHECK_TONE[c.status]].solid,
              )}
            />
            <span className="min-w-0 flex-1">
              <span className="font-medium">{c.label}</span>
              <span className="sr-only">: {t(`health.${c.status}`)}</span>
              <span className="block break-words text-xs text-muted-foreground">
                {c.reason}
              </span>
            </span>
            {c.status === 'pass' ? null : (
              <CategoryLink app={app} category={c.key} />
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}

// ref: ed66d1ad7883
