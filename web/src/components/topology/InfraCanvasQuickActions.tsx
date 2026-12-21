import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowUpDownGlassIcon, FileTextGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { canvasQuickActions } from '../../lib/canvasQuickActions'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import type { InspectorTab } from '../canvas/inspector/inspectorTabs'

const BUTTON_CLASS = cn(
  buttonVariants({ variant: 'ghost', size: 'icon' }),
  'max-sm:size-8',
)

interface Props {
  node: ProjectTopologyNode
  onOpenTab: (tab: InspectorTab) => void
}

// Logs and Scale reuse the inspector tabs and the manage section, no new views.
export function InfraCanvasQuickActions({ node, onOpenTab }: Props) {
  const { t } = useTranslation('infraCanvas')
  const actions = canvasQuickActions(node)
  if (actions.length === 0) return null
  const isApp = node.kind === 'app'
  return (
    <div
      role="group"
      aria-label={t('panel.actions')}
      className="flex items-center gap-1"
    >
      {actions.map((a) => {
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
