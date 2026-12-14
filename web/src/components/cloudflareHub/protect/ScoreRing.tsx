import { useTranslation } from 'react-i18next'

const TONE = (score: number) =>
  score >= 80
    ? 'text-tone-success'
    : score >= 50
      ? 'text-tone-warning'
      : 'text-tone-danger'

// Matte ring: a muted track and one solid arc, no glow; pathLength makes the dash a percent.
export function ScoreRing({ score }: Readonly<{ score: number }>) {
  const { t } = useTranslation('cloudflareHub')
  const value = Math.max(0, Math.min(100, Math.round(score)))
  return (
    <div
      role="img"
      aria-label={t('protect.score', { score: value })}
      className="relative size-16 shrink-0"
    >
      <svg
        viewBox="0 0 40 40"
        className="size-full -rotate-90"
        aria-hidden="true"
      >
        <circle
          cx="20"
          cy="20"
          r="16"
          fill="none"
          strokeWidth="5"
          className="stroke-muted"
        />
        <circle
          cx="20"
          cy="20"
          r="16"
          fill="none"
          strokeWidth="5"
          strokeLinecap="butt"
          pathLength={100}
          strokeDasharray={`${value} 100`}
          className={`stroke-current transition-[stroke-dasharray] duration-300 motion-reduce:transition-none ${TONE(value)}`}
        />
      </svg>
      <span className="absolute inset-0 grid place-items-center text-lg font-semibold tabular-nums">
        {value}
      </span>
    </div>
  )
}

// ref: ac6a291df05f
