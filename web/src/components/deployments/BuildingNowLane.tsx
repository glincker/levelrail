import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Card } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { Progress } from '@/components/ui/progress'
import type { Deployment } from '../../types/deployment'
import {
  durationMs,
  headline,
  stepPercent,
} from '../../lib/deploymentPresentation'
import { cancelReason } from '../../lib/deploymentReasons'
import { DeploymentNote } from './DeploymentNote'
import { StatusPill } from '@/components/kit'
import { StatusCell } from './DeploymentRow'
import { ClipReveal } from '@/components/ui/ClipReveal'

const LONG_RUNNING_MS =
  (Number(import.meta.env.VITE_DEPLOY_LONG_RUNNING_SECONDS) || 600) * 1000

// Rows past this stay folded so the history list is still on screen.
const VISIBLE_ROWS = Number(import.meta.env.VITE_DEPLOYMENTS_BUILDING_ROWS) || 3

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
  const [showAll, setShowAll] = useState(false)
  const listId = useId()
  const visible = showAll ? rows : rows.slice(0, VISIBLE_ROWS)
  return (
    <Card
      role="region"
      aria-label={t('lane.title')}
      className={cn(
        'gap-1 px-(--card-spacing) py-2',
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
          <ul id={listId} className="flex flex-col divide-y divide-border">
            {visible.map((d) => {
              const pct = stepPercent(d)
              const long =
                d.status === 'building' &&
                (durationMs(d, now) ?? 0) > LONG_RUNNING_MS
              return (
                <li
                  key={d.id}
                  className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 py-1.5"
                >
                  <button
                    type="button"
                    onClick={() => {
                      onOpen(d.id)
                    }}
                    className="flex min-w-0 flex-1 basis-60 items-center gap-2 rounded-md text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/60"
                  >
                    <span className="max-w-1/2 shrink-0 truncate text-sm font-medium">
                      <ClipReveal text={d.app} />
                      {d.app}
                    </span>
                    <span className="min-w-0 truncate text-xs text-muted-foreground">
                      <ClipReveal text={headline(d)} />
                      {headline(d)}
                    </span>
                  </button>
                  <StatusCell d={d} now={now} />
                  {d.status === 'building' && pct !== null && (
                    <Progress
                      value={pct}
                      aria-label={t('lane.progress')}
                      className="w-24"
                    />
                  )}
                  {long && (
                    <StatusPill
                      size="sm"
                      tone="warning"
                      label={t('lane.longRunning')}
                    />
                  )}
                  {d.status === 'queued' && (
                    <DeploymentNote d={d} onOpen={onOpen} />
                  )}
                  <Button
                    variant={long ? 'destructive' : 'outline'}
                    size="xs"
                    disabled={cancelReason(d) !== ''}
                    title={cancelReason(d) || undefined}
                    onClick={() => {
                      onCancel(d)
                    }}
                  >
                    {t('lane.cancel')}
                  </Button>
                </li>
              )
            })}
          </ul>
        )}
      </div>
      {rows.length > VISIBLE_ROWS && (
        <Button
          variant="ghost"
          size="xs"
          className="self-start"
          aria-expanded={showAll}
          aria-controls={listId}
          onClick={() => {
            setShowAll((v) => !v)
          }}
        >
          {showAll
            ? t('lane.showLess')
            : t('lane.showAll', { count: rows.length })}
        </Button>
      )}
    </Card>
  )
}
