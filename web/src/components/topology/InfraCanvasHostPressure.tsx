import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CircleXGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { TONE } from '@/components/kit/tone'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import { COARSE_HIT_Y } from '../../lib/canvasHitArea'
import { formatAbsoluteTime, formatRelativeTime } from '../../lib/relativeTime'
import { useNodeCapacity } from '../../queries/nodeCapacity'
import { useNodeListOptional } from '../../queries/nodes'
import type { CapacityLevel, CapacityMetric } from '../../types/nodeCapacity'
import type { ProjectTopologyNode } from '../../types/projectTopology'

const NODE_ID_PREFIX = 'node:'

interface PressureItem {
  key: 'disk' | 'memory' | 'heartbeat'
  level: 'warn' | 'critical'
  value: string
  detail: string
}

function usedPct(m: CapacityMetric | undefined): number | null {
  return m ? Math.round((100 - m.percent) * 10) / 10 : null
}

// Levels come from the server's own bands, so no threshold lives in the UI.
function metricItem(
  key: 'disk' | 'memory',
  m: CapacityMetric | undefined,
): PressureItem | null {
  const used = usedPct(m)
  if (!m || used === null || (m.level !== 'warn' && m.level !== 'critical')) {
    return null
  }
  return {
    key,
    level: m.level,
    value: `${Math.round(used)}%`,
    detail: `${used}%`,
  }
}

function pressureLevelTone(level: CapacityLevel) {
  return level === 'critical' ? TONE.danger : TONE.warning
}

interface Props {
  node: ProjectTopologyNode
}

export function InfraCanvasHostPressure({ node }: Props) {
  const { t } = useTranslation('infraCanvas')
  const nodeId = node.id.startsWith(NODE_ID_PREFIX)
    ? node.id.slice(NODE_ID_PREFIX.length)
    : ''
  const capacity = useNodeCapacity(nodeId)
  const nodes = useNodeListOptional()
  if (!nodeId || node.draft || node.removed) return null

  const host = nodes.data?.find((n) => n.id === nodeId)
  const metrics = capacity.data?.status.metrics ?? []
  const items: PressureItem[] = []
  const disk = metricItem(
    'disk',
    metrics.find((m) => m.name === 'disk'),
  )
  const mem = metricItem(
    'memory',
    metrics.find((m) => m.name === 'memory'),
  )
  if (disk) items.push(disk)
  if (mem) items.push(mem)
  if (host?.status === 'offline' && host.last_seen_at) {
    const age = formatRelativeTime(host.last_seen_at)
    items.push({ key: 'heartbeat', level: 'critical', value: age, detail: age })
  }
  if (items.length === 0) return null

  return (
    <ul
      aria-label={t('pressure.label', { name: node.label })}
      className="absolute -bottom-2.5 left-2 z-10 m-0 flex list-none gap-1 p-0"
    >
      {items.map((item) => {
        const tone = pressureLevelTone(item.level)
        const Icon =
          item.level === 'critical' ? CircleXGlassIcon : TriangleAlertGlassIcon
        const short = t(`pressure.${item.key}`, { value: item.value })
        const tip =
          item.key === 'heartbeat'
            ? t('pressure.heartbeatTip', {
                age: item.detail,
                at: formatAbsoluteTime(host?.last_seen_at ?? ''),
              })
            : t(`pressure.${item.key}Tip`, { value: item.detail })
        return (
          <li key={item.key}>
            <Tooltip>
              <TooltipTrigger
                render={
                  <Link
                    to="/alerts"
                    aria-label={t('pressure.setup', { label: short })}
                    onPointerDown={(e) => e.stopPropagation()}
                    className={cn(
                      'flex items-center gap-0.5 rounded-full border px-1.5 text-xs font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                      tone.soft,
                      tone.border,
                      tone.text,
                      COARSE_HIT_Y,
                    )}
                  />
                }
              >
                <Icon className="size-3" aria-hidden="true" />
                <span>{short}</span>
              </TooltipTrigger>
              <TooltipContent>
                {tip} {t('pressure.setupHint')}
              </TooltipContent>
            </Tooltip>
          </li>
        )
      })}
    </ul>
  )
}

// ref: 85830727aad2
