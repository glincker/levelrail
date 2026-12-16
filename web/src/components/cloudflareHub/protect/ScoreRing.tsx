import { useId } from 'react'
import { useTranslation } from 'react-i18next'

// Stop colours come from the tone tokens so light and OLED dark both read.
const STOPS = (score: number) =>
  score >= 80
    ? ['var(--color-tone-success-solid)', 'var(--color-tone-success)']
    : score >= 50
      ? ['var(--color-tone-warning-solid)', 'var(--color-tone-warning)']
      : ['var(--color-tone-danger-solid)', 'var(--color-tone-danger)']

// Matte ring: a muted track and one solid arc, no glow; pathLength makes the dash a percent.
export function ScoreRing({ score }: Readonly<{ score: number }>) {
  const { t } = useTranslation('cloudflareHub')
  const value = Math.max(0, Math.min(100, Math.round(score)))
  const gid = useId()
  const [from, to] = STOPS(value)
  return (
    <div
      role="img"
      aria-label={t('protect.score', { score: value })}
      className="relative size-24 shrink-0"
    >
      <svg
        viewBox="0 0 40 40"
        className="size-full -rotate-90"
        aria-hidden="true"
      >
        <defs>
          <linearGradient id={gid} x1="0" y1="0" x2="1" y2="1">
            <stop offset="0%" stopColor={from} />
            <stop offset="100%" stopColor={to} />
          </linearGradient>
        </defs>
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
          strokeLinecap="round"
          pathLength={100}
          strokeDasharray={`${value} 100`}
          stroke={`url(#${gid})`}
          className="transition-[stroke-dasharray] duration-300 motion-reduce:transition-none"
        />
      </svg>
      <span className="absolute inset-0 grid place-items-center text-2xl font-semibold text-foreground tabular-nums">
        {value}
      </span>
    </div>
  )
}

// ref: ac6a291df05f
