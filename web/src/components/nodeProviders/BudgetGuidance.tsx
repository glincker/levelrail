import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { formatMicros } from '@/lib/providerHub'
import type { BudgetGuidanceState } from '@/hooks/useBudgetGuidance'

export function BudgetGuidance({ g }: { g: BudgetGuidanceState }) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub.guidance' })
  if (g.monthlyMicros === null || g.hourlyMicros === null) return null
  return (
    <div
      role={g.blocked ? 'alert' : 'status'}
      className="space-y-1 rounded-lg border border-border bg-muted/30 p-3 text-sm"
    >
      <p className="tabular-nums">
        {t('estimate', {
          hourly: formatMicros(g.hourlyMicros, g.currency, { precise: true }),
          monthly: formatMicros(g.monthlyMicros, g.currency),
        })}
      </p>
      {g.row ? (
        <p
          className={
            g.blocked
              ? 'text-xs text-tone-danger'
              : g.over
                ? 'text-xs text-tone-warning'
                : 'text-xs text-muted-foreground'
          }
        >
          {g.blocked
            ? t('exceeds', {
                remaining: formatMicros(
                  Math.max(0, g.row.remainingMicros),
                  g.row.currency,
                ),
              })
            : t(
                !g.over
                  ? 'headroom'
                  : g.row.applies
                    ? 'warnOver'
                    : 'otherScope',
                {
                  remaining: formatMicros(
                    Math.max(0, g.row.remainingMicros),
                    g.row.currency,
                  ),
                },
              )}
        </p>
      ) : null}
    </div>
  )
}

export function BudgetRefusal({
  message,
  providerId,
  onNavigate,
}: {
  message: string
  providerId: string
  onNavigate: () => void
}) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub.guidance' })
  return (
    <Alert variant="destructive">
      <TriangleAlertGlassIcon className="text-destructive" size="1.7em" />
      <AlertDescription>
        <span className="block font-medium">{t('refusedTitle')}</span>
        <span className="block">{message}</span>
        <Link
          to="/hubs/provider/$providerId"
          params={{ providerId }}
          onClick={onNavigate}
          className="underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        >
          {t('openBudget')}
        </Link>
      </AlertDescription>
    </Alert>
  )
}

// ref: 58e7b1a24566
