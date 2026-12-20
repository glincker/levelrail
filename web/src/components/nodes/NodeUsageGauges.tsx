import { useTranslation } from 'react-i18next'
import type { NodeResourceUsage } from '../../types/fleetResourceUsage'
import {
  diskPercent,
  formatPercent,
  memoryPercent,
  pressureLevel,
  type PressureLevel,
} from './pressureLevels'

const STROKE: Record<PressureLevel, string> = {
  ok: 'stroke-tone-success-solid',
  warn: 'stroke-tone-warning-solid',
  critical: 'stroke-tone-danger-solid',
}

function Gauge({ label, percent }: { label: string; percent: number | null }) {
  const { t } = useTranslation('nodePressure')
  const level = percent === null ? 'ok' : pressureLevel(percent)
  const text = percent === null ? '-' : formatPercent(percent)
  return (
    <span className="flex flex-col items-center gap-0.5">
      <span
        role="meter"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={percent === null ? undefined : Math.min(percent, 100)}
        aria-valuetext={percent === null ? t('pressure.unknown') : text}
        className="relative size-9"
      >
        <svg
          viewBox="0 0 36 36"
          aria-hidden="true"
          className="size-full -rotate-90"
        >
          <circle
            cx="18"
            cy="18"
            r="15.5"
            fill="none"
            strokeWidth="3"
            pathLength="100"
            strokeDasharray={percent === null ? '2 3' : undefined}
            className="stroke-foreground/15 dark:stroke-muted"
          />
          {percent === null ? null : (
            <circle
              cx="18"
              cy="18"
              r="15.5"
              fill="none"
              strokeWidth="3"
              pathLength="100"
              strokeLinecap="round"
              strokeDasharray={`${Math.min(percent, 100)} 100`}
              className={STROKE[level]}
            />
          )}
        </svg>
        <span className="absolute inset-0 grid place-items-center text-glinr-xs font-semibold text-foreground tabular-nums">
          {percent === null ? '-' : text.replace('%', '')}
        </span>
      </span>
      <span className="text-glinr-xs text-muted-foreground">{label}</span>
    </span>
  )
}

/** Compact CPU, memory and disk rings for the server list; detail page keeps bars. */
export function NodeUsageGauges({ usage }: { usage?: NodeResourceUsage }) {
  const { t } = useTranslation('nodePressure')
  return (
    <span className="grid w-fit grid-cols-3 gap-2">
      <Gauge
        label={t('pressure.cpu')}
        percent={usage?.host_cpu_busy_percent ?? null}
      />
      <Gauge label={t('pressure.memory')} percent={memoryPercent(usage)} />
      <Gauge label={t('pressure.disk')} percent={diskPercent(usage)} />
    </span>
  )
}

// ref: 38e9ea8c94c2
