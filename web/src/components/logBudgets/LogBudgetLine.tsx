import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Progress } from '@/components/ui/progress'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useLogUsage } from '../../queries/logBudgets'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { pressureLevel } from '../nodes/pressureLevels'
import { TrimLogsButton } from './TrimLogsButton'
import { splitBytes } from './format'

export const LOGS_RETENTION_SETTING = 'telemetry.logs_retention'

const TONE = {
  ok: '',
  warn: '[&_[data-slot=progress-indicator]]:bg-tone-warning-solid',
  critical: '[&_[data-slot=progress-indicator]]:bg-destructive',
} as const

// The duration setting arrives as a Go duration such as "720h0m0s".
function retentionHours(raw: unknown): number | null {
  const m = /^(\d+)h/.exec(String(raw))
  return m ? Number(m[1]) : null
}

/** LogBudgetLine states one app's log usage, budget and retention with a one tap trim. */
export function LogBudgetLine({ app }: { app: string }) {
  const { t } = useTranslation('logBudgets')
  const isRoot = useIsRoot()
  const usage = useLogUsage()
  const retention = useRuntimeSettings([LOGS_RETENTION_SETTING])
  const row = usage.data?.apps.find((a) => a.app === app)
  if (!row) return null
  const fmt = (bytes: number) => {
    const { n, unit } = splitBytes(bytes)
    return t(`bytes.${unit}`, { n })
  }
  const hours = retentionHours(
    retention.data?.settings.find((s) => s.key === LOGS_RETENTION_SETTING)
      ?.value,
  )
  const pct = row.percent === null ? null : Math.min(row.percent, 100)
  const text =
    row.budget_bytes > 0
      ? t('lineUsage', { used: fmt(row.bytes), budget: fmt(row.budget_bytes) })
      : t('lineUnlimited', { used: fmt(row.bytes) })
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
      <span className="tabular-nums text-foreground">{text}</span>
      {pct !== null && (
        <Progress
          value={pct}
          aria-label={t('lineGauge', { app })}
          className={`w-28 ${TONE[pressureLevel(pct)]}`}
        />
      )}
      {hours !== null && (
        <span>
          {hours % 24 === 0
            ? t('keptDays', { days: hours / 24 })
            : t('keptHours', { hours })}
          {' · '}
          <Link
            to="/settings/security-runtime"
            search={{ q: LOGS_RETENTION_SETTING }}
            className="underline underline-offset-4"
          >
            {t('changeRetention')}
          </Link>
        </span>
      )}
      {isRoot && row.percent !== null && row.percent > 100 && (
        <TrimLogsButton app={app} />
      )}
    </div>
  )
}

// ref: 61073f76cde0
