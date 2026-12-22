import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { TONE } from '../kit/tone'
import { LEVEL_TONE, type NasLevel } from '../nas/nasModel'
import { Card, Dot } from './parts'

const LEVELS: NasLevel[] = ['critical', 'warning', 'unknown', 'ok']

export interface Group {
  id: 'nas' | 'servers' | 'network'
  levels: NasLevel[]
}

// Donut of every device by level; pathLength 100 keeps the dash maths in percent.
function Donut({ levels }: Readonly<{ levels: NasLevel[] }>) {
  const total = levels.length
  const shares = LEVELS.map((level) =>
    total > 0 ? (levels.filter((l) => l === level).length / total) * 100 : 0,
  )
  return (
    <svg
      viewBox="0 0 40 40"
      className="size-24 shrink-0 -rotate-90"
      aria-hidden="true"
    >
      <circle
        cx="20"
        cy="20"
        r="16"
        fill="none"
        strokeWidth="6"
        className="stroke-muted"
      />
      {LEVELS.map((level, i) => {
        const share = shares[i] ?? 0
        const start = shares.slice(0, i).reduce((sum, n) => sum + n, 0)
        return share > 0 ? (
          <circle
            key={level}
            cx="20"
            cy="20"
            r="16"
            fill="none"
            strokeWidth="6"
            pathLength="100"
            strokeDasharray={`${String(share)} ${String(100 - share)}`}
            strokeDashoffset={-start}
            className={cn('stroke-current', TONE[LEVEL_TONE[level]].text)}
          />
        ) : null
      })}
    </svg>
  )
}

export function HealthSummary({
  groups,
  critical,
  warning,
  loading,
  failed,
}: Readonly<{
  groups: Group[]
  critical: number
  warning: number
  loading: boolean
  failed: boolean
}>) {
  const { t } = useTranslation('homelab')
  const all = groups.flatMap((g) => g.levels)
  const verdict = critical
    ? 'critical'
    : warning
      ? 'warning'
      : failed || loading || all.length === 0
        ? 'unknown'
        : 'ok'
  return (
    <Card
      label={t('health')}
      className={cn(
        'flex-row flex-wrap items-center gap-5',
        TONE[LEVEL_TONE[verdict]].soft,
      )}
    >
      <Donut levels={all} />
      <div className="min-w-0 flex-1 basis-40" role="status">
        <p
          className={cn(
            'text-xl font-semibold',
            TONE[LEVEL_TONE[verdict]].text,
          )}
        >
          {loading ? t('checking') : t(`verdict.${verdict}`)}
        </p>
        <p className="text-muted-foreground tabular-nums">
          {t('counts.critical', { count: critical })}
          {' · '}
          {t('counts.warning', { count: warning })}
        </p>
        {failed ? <p className="text-tone-danger">{t('partial')}</p> : null}
      </div>
      <ul className="grid w-full grid-cols-3 gap-2 sm:w-auto">
        {groups.map((g) => (
          <li key={g.id}>
            <a
              href={`#homelab-${g.id}`}
              className="flex min-w-0 flex-col gap-1 rounded-lg bg-card p-3 ring-1 ring-foreground/10 hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none sm:min-w-28"
            >
              <span className="text-2xl font-semibold tabular-nums">
                {g.levels.length}
              </span>
              <span className="text-xs text-muted-foreground">
                {t(`group.${g.id}`)}
              </span>
              <span className="flex flex-wrap gap-1">
                {g.levels.map((level, i) => (
                  <Dot key={i} tone={LEVEL_TONE[level]} />
                ))}
              </span>
              <span className="sr-only">
                {g.levels.map((level) => t(`level.${level}`)).join(', ')}
              </span>
            </a>
          </li>
        ))}
      </ul>
    </Card>
  )
}

// ref: e42bac836f7f
