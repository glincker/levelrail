import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArrowUpDownGlassIcon,
  FileTextGlassIcon,
  RocketGlassIcon,
  RotateCwGlassIcon,
} from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useAbilities } from '../../hooks/useAbilities'
import { canvasQuickActions } from '../../lib/canvasQuickActions'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import type { InspectorTab } from '../canvas/inspector/inspectorTabs'

const BUTTON_CLASS = cn(
  buttonVariants({ variant: 'ghost', size: 'icon' }),
  'max-sm:size-8',
)

export type QueueAppAction = 'restart' | 'redeploy'

interface Props {
  node: ProjectTopologyNode
  onOpenTab: (tab: InspectorTab) => void
  // Present only where a draft exists; without it the draft actions are hidden.
  onQueueAction?: (node: ProjectTopologyNode, action: QueueAppAction) => void
  queued?: readonly QueueAppAction[]
}

// Logs and Scale reuse the inspector tabs and the manage section, no new views.
export function InfraCanvasQuickActions({
  node,
  onOpenTab,
  onQueueAction,
  queued = [],
}: Props) {
  const { t } = useTranslation('infraCanvas')
  const abilities = useAbilities()
  const actions = canvasQuickActions(node, abilities).filter(
    (a) => a.kind !== 'draft' || onQueueAction,
  )
  if (actions.length === 0) return null
  const isApp = node.kind === 'app'
  return (
    <div
      role="group"
      aria-label={t('panel.actions')}
      className="flex items-center gap-1"
    >
      {actions.map((a) => {
        if (a.kind === 'draft') {
          const action: QueueAppAction =
            a.key === 'restart' ? 'restart' : 'redeploy'
          const done = queued.includes(action)
          const name = t(`quick.${action}`)
          const label = done
            ? t('quick.queued', { action: name })
            : t(
                action === 'restart'
                  ? 'quick.queueRestart'
                  : 'quick.queueRedeploy',
              )
          const DraftIcon =
            action === 'restart' ? RotateCwGlassIcon : RocketGlassIcon
          return (
            <button
              key={a.key}
              type="button"
              className={BUTTON_CLASS}
              aria-label={label}
              title={label}
              disabled={done}
              onClick={() => onQueueAction?.(node, action)}
            >
              <DraftIcon className="size-4" aria-hidden="true" />
            </button>
          )
        }
        const label = a.key === 'logs' ? t('quick.logs') : t('quick.scale')
        const Icon = a.key === 'logs' ? FileTextGlassIcon : ArrowUpDownGlassIcon
        if (!isApp) {
          return (
            <Link
              key={a.key}
              to="/databases/$name/logs"
              params={{ name: node.label }}
              className={BUTTON_CLASS}
              aria-label={label}
              title={label}
            >
              <Icon className="size-4" aria-hidden="true" />
            </Link>
          )
        }
        return (
          <button
            key={a.key}
            type="button"
            className={BUTTON_CLASS}
            aria-label={label}
            title={label}
            onClick={() => {
              onOpenTab(a.key === 'logs' ? 'logs' : 'overview')
            }}
          >
            <Icon className="size-4" aria-hidden="true" />
          </button>
        )
      })}
    </div>
  )
}

// ref: 976cf2002078
