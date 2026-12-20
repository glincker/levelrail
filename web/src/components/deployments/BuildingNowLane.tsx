import { useTranslation } from 'react-i18next'
import { Card } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { Progress } from '@/components/ui/progress'
import type { Deployment } from '../../types/deployment'
import { headline, stepPercent } from '../../lib/deploymentPresentation'
import { cancelReason } from '../../lib/deploymentReasons'
import { DeploymentNote } from './DeploymentNote'
import { StatusCell } from './DeploymentRow'

export interface BuildingNowLaneProps {
  rows: Deployment[]
  now: number
  onOpen: (id: string) => void
  onCancel: (d: Deployment) => void
}

export function BuildingNowLane({
  rows,
  now,
  onOpen,
  onCancel,
}: BuildingNowLaneProps) {
  const { t } = useTranslation('deploys')
  return (
    <Card
      role="region"
      aria-label={t('lane.title')}
      className={cn(
        '@container gap-2 px-(--card-spacing)',
        rows.length === 0 && 'sr-only',
      )}
    >
      <h2 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight)">
        {t('lane.title')}
      </h2>
      <div aria-live="polite" aria-atomic="false">
        <p className="sr-only">
          {rows.length === 0
            ? t('lane.none')
            : t('lane.count', { count: rows.length })}
        </p>
        {rows.length > 0 && (
          <ul className="grid gap-2 @xl:grid-cols-2 @4xl:grid-cols-3">
            {rows.map((d) => {
              const pct = stepPercent(d)
              return (
                <li
                  key={d.id}
                  className="flex min-w-0 flex-col gap-2 rounded-lg bg-muted/40 p-3"
                >
                  <button
                    type="button"
                    onClick={() => {
                      onOpen(d.id)
                    }}
                    className="flex w-full min-w-0 flex-col gap-1.5 rounded-md text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/60"
                  >
                    <span className="flex items-center justify-between gap-2">
                      <span
                        className="truncate text-sm font-medium"
                        title={d.app}
                      >
                        {d.app}
                      </span>
                      <StatusCell d={d} now={now} />
                    </span>
                    <span
                      className="truncate text-xs text-muted-foreground"
                      title={headline(d)}
                    >
                      {headline(d)}
                    </span>
                    {d.status === 'building' && pct !== null && (
                      <Progress value={pct} aria-label={t('lane.progress')} />
                    )}
                  </button>
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="min-w-0">
                      {d.status === 'queued' && (
                        <DeploymentNote d={d} onOpen={onOpen} />
                      )}
                    </span>
                    <Button
                      variant="outline"
                      size="xs"
                      disabled={cancelReason(d) !== ''}
                      title={cancelReason(d) || undefined}
                      onClick={() => {
                        onCancel(d)
                      }}
                    >
                      {t('lane.cancel')}
                    </Button>
                  </div>
                </li>
              )
            })}
          </ul>
        )}
      </div>
    </Card>
  )
}
