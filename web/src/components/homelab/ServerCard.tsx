import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { StatusBadge } from '@/components/ui/status-badge'
import type { NodeResourceUsage } from '../../types/fleetResourceUsage'
import type { NodeResource } from '../../types/nodeDetail'
import { FillBar } from '../kit/FillBar'
import { LEVEL_TONE } from '../nas/nasModel'
import { nodeLevel } from './homelabModel'
import { Card } from './parts'

function percent(used?: number, total?: number): number | undefined {
  return used === undefined || !total
    ? undefined
    : Math.round((used / total) * 100)
}

export function ServerCard({
  node,
  usage,
}: Readonly<{ node: NodeResource; usage?: NodeResourceUsage }>) {
  const { t } = useTranslation('homelab')
  const level = nodeLevel(node)
  const memory =
    usage?.memory_available_bytes === undefined
      ? undefined
      : percent(
          (usage.memory_total_bytes ?? 0) - usage.memory_available_bytes,
          usage.memory_total_bytes,
        )
  const meters = [
    { id: 'cpu', value: usage?.host_cpu_busy_percent },
    { id: 'memory', value: memory },
    {
      id: 'disk',
      value: percent(usage?.disk_used_bytes, usage?.disk_total_bytes),
    },
  ] as const
  // An offline server's last numbers are stale, so they are not shown.
  const stale = node.status === 'offline'
  return (
    <Card label={node.name}>
      <div className="flex flex-wrap items-center gap-2">
        <ServerGlassIcon className="size-7 shrink-0" aria-hidden="true" />
        <div className="min-w-0 flex-1 basis-32">
          <h3 className="font-semibold break-all">
            <Link
              to="/nodes/$id"
              params={{ id: node.id }}
              className="rounded hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            >
              {node.name}
            </Link>
          </h3>
          {node.address ? (
            <p className="text-xs break-all text-muted-foreground">
              {node.address}
            </p>
          ) : null}
        </div>
        <StatusBadge
          tone={LEVEL_TONE[level]}
          label={t(`server.${node.status}`)}
        />
      </div>
      <dl className="grid grid-cols-[auto_1fr_auto] items-center gap-x-3 gap-y-2 text-xs">
        {meters.map((m) => (
          <div key={m.id} className="contents">
            <dt className="text-muted-foreground">{t(`meter.${m.id}`)}</dt>
            <dd>
              <FillBar
                value={stale ? 0 : (m.value ?? 0)}
                label={t('usedLabel', { name: t(`meter.${m.id}`) })}
                tone="info"
              />
            </dd>
            <dd className="text-right tabular-nums">
              {stale || m.value === undefined
                ? t('noData')
                : `${String(Math.round(m.value))}%`}
            </dd>
          </div>
        ))}
      </dl>
    </Card>
  )
}

// ref: 37b9d4a15816
