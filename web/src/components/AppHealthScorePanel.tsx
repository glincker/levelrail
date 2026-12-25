import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  RotateCcwGlassIcon,
  TriangleAlertGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge, type badgeVariants } from '@/components/ui/badge'
import type { VariantProps } from 'class-variance-authority'
import { Skeleton } from '@/components/ui/skeleton'
import { buttonVariants } from '@/components/ui/button'
import { InfoTip } from '@/components/ui/info-tip'
import { useAppHealthScore } from '../queries/healthScore'
import { AppHealthExplainLine } from './AppHealthExplainLine'
import type { HealthScoreStatus } from '../types/healthScore'
import { ApiError } from '../lib/apiError'

// Per-app "is this production-ready" summary, synthesizing signals this
// dashboard otherwise shows only one at a time on separate pages (deploy
// history, alerts, domains/TLS, secrets, volume backups): see
// GET /api/v1/apps/{name}/health-score's own doc comment
// (internal/api/app_health_score.go) for exactly which real store reads
// back each category. Deliberately not a numeric score: a vague
// percentage hides which specific thing needs attention, a one-line
// reason per category does not.

const STATUS_LABEL_KEY = {
  pass: 'healthScore.status.pass',
  warn: 'healthScore.status.warn',
  fail: 'healthScore.status.fail',
} as const satisfies Record<HealthScoreStatus, string>

const STATUS_BADGE_VARIANT: Record<
  HealthScoreStatus,
  VariantProps<typeof badgeVariants>['variant']
> = {
  pass: 'success',
  warn: 'warning',
  fail: 'destructive',
}

const STATUS_ICON: Record<HealthScoreStatus, UiIcon> = {
  pass: CircleCheckGlassIcon,
  warn: TriangleAlertGlassIcon,
  fail: CircleAlertGlassIcon,
}

const STATUS_ICON_CLASS: Record<HealthScoreStatus, string> = {
  pass: 'text-tone-success',
  warn: 'text-tone-warning',
  fail: 'text-tone-danger',
}

export function AppHealthScorePanel({ appName }: { appName: string }) {
  const { t } = useTranslation('common')
  const { data: score, isLoading, error, refetch } = useAppHealthScore(appName)
  const notFound = error instanceof ApiError && error.status === 404
  const actionable = (score?.categories ?? []).filter(
    (c) => c.status !== 'pass',
  )

  return (
    <Card size="sm">
      <CardHeader className="flex-row flex-wrap items-center justify-between gap-2">
        <CardTitle className="text-sm font-semibold">
          {t('healthScore.title')}
        </CardTitle>
        {score ? (
          <Badge variant={STATUS_BADGE_VARIANT[score.status]}>
            {t(STATUS_LABEL_KEY[score.status])}
          </Badge>
        ) : null}
      </CardHeader>
      <CardContent>
        {isLoading ? (
          <div className="space-y-2" aria-hidden="true">
            <Skeleton className="h-5 w-full" />
            <Skeleton className="h-5 w-2/3" />
          </div>
        ) : error ? (
          <div className="flex flex-wrap items-center gap-2">
            <p className="min-w-0 text-xs text-muted-foreground">
              {notFound
                ? t('healthScore.notFound', { appName })
                : t('healthScore.loadFailed', { message: error.message })}
            </p>
            {notFound ? (
              <Link
                to="/apps"
                className={buttonVariants({ size: 'xs', variant: 'outline' })}
              >
                {t('actions.backToApps')}
              </Link>
            ) : (
              <button
                type="button"
                onClick={() => void refetch()}
                className={buttonVariants({ size: 'xs', variant: 'outline' })}
              >
                <RotateCcwGlassIcon className="size-4" aria-hidden="true" />
                {t('actions.retry')}
              </button>
            )}
          </div>
        ) : (
          <>
            <AppHealthExplainLine appName={appName} />
            <p className="text-xs text-muted-foreground">
              {actionable.length === 0
                ? t('healthScore.allClear')
                : t('healthScore.summary', {
                    pass: (score?.categories.length ?? 0) - actionable.length,
                    total: score?.categories.length ?? 0,
                  })}
            </p>
            <ul className="mt-1 divide-y divide-border">
              {actionable.map((category) => {
                const Icon = STATUS_ICON[category.status]
                return (
                  <li
                    key={category.key}
                    className="flex items-center gap-2 py-1 text-sm"
                  >
                    <Icon
                      className={`size-4 shrink-0 ${STATUS_ICON_CLASS[category.status]}`}
                      aria-hidden="true"
                    />
                    <span className="min-w-0 flex-1">
                      {category.label}
                      <span className="sr-only">
                        : {t(STATUS_LABEL_KEY[category.status])}
                      </span>
                    </span>
                    <InfoTip label={category.label}>{category.reason}</InfoTip>
                  </li>
                )
              })}
            </ul>
          </>
        )}
      </CardContent>
    </Card>
  )
}
