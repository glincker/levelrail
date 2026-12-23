import { lazy, Suspense, useState } from 'react'
import {
  LockGlassIcon,
  LockOpenGlassIcon,
  MaximizeGlassIcon,
} from '@thesvg/ui-react'
import { Sparkline } from '@/components/kit/Sparkline'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatBytes } from '@/lib/format'
import { useCordonNode, useUncordonNode } from '../../../queries/nodes'
import type { NodeResource } from '../../../types/nodeDetail'
import { useServerTrend } from './serverTrend'

const DrainNodeDialog = lazy(() =>
  import('../../DrainNodeDialog').then((m) => ({ default: m.DrainNodeDialog })),
)

function Trend({
  label,
  values,
  format,
}: {
  label: string
  values: number[]
  format: (value: number) => string
}) {
  const t = useUntypedNamespaceT('canvas')
  const last = values[values.length - 1]
  // A single sample is not a trend, so nothing is drawn.
  if (last === undefined || values.length < 2) return null
  const value = format(last)
  return (
    <div className="min-w-0 flex-1">
      <p className="flex justify-between gap-2 text-xs text-muted-foreground">
        <span>{label}</span>
        <span className="font-medium text-foreground tabular-nums">
          {value}
        </span>
      </p>
      <Sparkline
        values={values}
        width="fill"
        height={28}
        fill
        ariaLabel={t('zones.trend.label', { name: label, value })}
      />
    </div>
  )
}

// Live trend, round trip time and the two placement actions of one server card.
export function ServerCardActions({
  node,
  total,
  rttMs,
  canPause,
  canDrain,
}: {
  node: NodeResource
  // Apps and databases placed here, from every project.
  total: number
  rttMs?: number
  canPause: boolean
  canDrain: boolean
}) {
  const t = useUntypedNamespaceT('canvas')
  const cpu = useServerTrend(node.id, 'cpu_percent')
  const memory = useServerTrend(node.id, 'memory_usage_bytes')
  const [draining, setDraining] = useState(false)
  const [pausing, setPausing] = useState(false)
  const cordon = useCordonNode()
  const uncordon = useUncordonNode()
  const paused = !node.schedulable
  const mutation = paused ? uncordon : cordon
  const key = paused ? 'resume' : 'pause'
  const PauseIcon = paused ? LockOpenGlassIcon : LockGlassIcon

  return (
    <>
      {cpu.length > 1 || memory.length > 1 ? (
        <div className="flex gap-3">
          <Trend
            label={t('zones.trend.cpu')}
            values={cpu}
            format={(v) => `${Math.round(v)}%`}
          />
          <Trend
            label={t('zones.trend.memory')}
            values={memory}
            format={formatBytes}
          />
        </div>
      ) : null}
      {rttMs !== undefined ? (
        <p className="text-xs text-muted-foreground tabular-nums">
          {t('zones.rtt', { ms: rttMs })}
        </p>
      ) : null}
      {canPause || canDrain ? (
        <div className="flex flex-wrap gap-2">
          {canPause ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="flex-1"
              onClick={() => setPausing(true)}
            >
              <PauseIcon className="size-4" aria-hidden="true" />
              {t(`zones.${key}.trigger`)}
            </Button>
          ) : null}
          {canDrain ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="flex-1"
              onClick={() => setDraining(true)}
            >
              <MaximizeGlassIcon className="size-4" aria-hidden="true" />
              {t('zones.drain')}
            </Button>
          ) : null}
        </div>
      ) : null}
      {pausing ? (
        <ConfirmDialog
          open
          onOpenChange={(next) => {
            if (next) return
            setPausing(false)
            mutation.reset()
          }}
          title={t(`zones.${key}.title`, { name: node.name })}
          description={t(`zones.${key}.preview`, { total })}
          confirmLabel={t(`zones.${key}.trigger`)}
          pendingLabel={t('zones.saving')}
          pending={mutation.isPending}
          error={mutation.isError ? mutation.error.message : null}
          onConfirm={() =>
            mutation.mutate(node.id, { onSuccess: () => setPausing(false) })
          }
        />
      ) : null}
      {draining ? (
        <Suspense fallback={null}>
          <DrainNodeDialog
            node={node}
            control={{
              open: true,
              onOpenChange: setDraining,
              hideTrigger: true,
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: 51fbf2151ef3
