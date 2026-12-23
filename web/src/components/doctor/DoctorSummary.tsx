import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  RefreshCwGlassIcon,
} from '@thesvg/ui-react'
import { StatusHero, type Tone } from '@/components/kit'
import { TONE } from '@/components/kit/tone'
import { DoctorFixAll } from './DoctorFixAll'
import { StandingFixList } from '../fixit/StandingToggle'
import type { SeverityCounts } from '../../lib/doctorModel'
import { cn } from '@/lib/utils'

const PARTS = [
  { id: 'ok', tone: 'success', fill: 'fill-tone-success-solid' },
  { id: 'warn', tone: 'warning', fill: 'fill-tone-warning-solid' },
  { id: 'fail', tone: 'danger', fill: 'fill-tone-danger-solid' },
  { id: 'unknown', tone: 'neutral', fill: 'fill-tone-neutral-solid' },
] as const

/** DoctorSummary shows the run as one state, a proportional bar and the next action. */
export function DoctorSummary({
  counts,
  running,
  done,
  total,
  actions,
  onRerun,
}: Readonly<{
  counts: SeverityCounts
  running: boolean
  done: number
  total: number
  actions: ReactNode
  onRerun: () => void
}>) {
  const { t } = useTranslation('settings')
  const tone: Tone = running
    ? 'info'
    : counts.fail > 0
      ? 'danger'
      : counts.warn > 0
        ? 'warning'
        : 'success'
  const headline = running
    ? t('doctorPage.progress', { done, total })
    : counts.fail > 0
      ? t('doctorPage.failedTitle', { count: counts.fail })
      : counts.warn > 0
        ? t('doctorPage.warnTitle', { count: counts.warn })
        : t('doctorPage.allPassedTitle')
  const parts = PARTS.filter((p) => counts[p.id] > 0)
  const sum = parts.reduce((n, p) => n + counts[p.id], 0)
  const offsets = parts.map((_, i) =>
    parts.slice(0, i).reduce((n, p) => n + counts[p.id], 0),
  )
  return (
    <StatusHero
      tone={tone}
      icon={
        running ? (
          <RefreshCwGlassIcon />
        ) : counts.fail > 0 ? (
          <CircleXGlassIcon />
        ) : counts.warn > 0 ? (
          <CircleAlertGlassIcon />
        ) : (
          <CircleCheckGlassIcon />
        )
      }
      headline={headline}
      actions={actions}
    >
      {sum > 0 ? (
        <div className="space-y-2">
          <svg
            aria-hidden="true"
            viewBox="0 0 100 8"
            preserveAspectRatio="none"
            className="h-2.5 w-full overflow-hidden rounded-full bg-muted"
          >
            {parts.map((p, i) => (
              <rect
                key={p.id}
                x={((offsets[i] ?? 0) / sum) * 100}
                width={(counts[p.id] / sum) * 100}
                height="8"
                className={p.fill}
              />
            ))}
          </svg>
          <ul className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
            {parts.map((p) => (
              <li key={p.id} className="flex items-center gap-1.5">
                <span
                  aria-hidden="true"
                  className={cn('size-2.5 rounded-full', TONE[p.tone].solid)}
                />
                {t(`doctorPage.counts.${p.id}`, { count: counts[p.id] })}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {running ? null : <DoctorFixAll onDone={onRerun} />}
      <StandingFixList />
    </StatusHero>
  )
}

// ref: 7dc9668b533f
