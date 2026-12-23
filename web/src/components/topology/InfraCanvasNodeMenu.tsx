import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from '@tanstack/react-router'
import { ContextMenu } from '@base-ui/react/context-menu'
import {
  TriangleAlertGlassIcon,
  ArrowUpRightGlassIcon,
  RocketGlassIcon,
  RotateCwGlassIcon,
  SettingsGlassIcon,
  TerminalGlassIcon,
  ZapGlassIcon,
} from '@thesvg/ui-react'
import { toast } from '@/components/ui/toast'
import { useRestartApp } from '@/queries/apps'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import type { InspectorTab } from '../canvas/inspector/inspectorTabs'
import { failureWindow } from '../../lib/canvasFlows'
import { InfraCanvasLogPeek } from './InfraCanvasLogPeek'

const ITEM =
  'flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-sm outline-hidden select-none data-highlighted:bg-foreground/[0.06] data-highlighted:text-foreground [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground'

// One menu for the whole surface: the right clicked node is read from the
// event target, so 50 nodes cost one listener. Shift+F10 works on a focused node.
export function InfraCanvasNodeMenu({
  nodes,
  onOpen,
  onQuick,
  failure,
  className,
  children,
}: {
  nodes: ReadonlyMap<string, ProjectTopologyNode>
  // Failure time of a failing node ('' when unknown), undefined when healthy.
  failure?: (id: string) => string | undefined
  onOpen: (id: string, tab?: InspectorTab) => void
  // Opens the quick action sheet: the keyboard route to the touch long press.
  onQuick?: (id: string) => void
  className?: string
  children: ReactNode
}) {
  const { t } = useTranslation('infraCanvas')
  const navigate = useNavigate()
  const restart = useRestartApp()
  const [target, setTarget] = useState<ProjectTopologyNode | null>(null)
  const [peek, setPeek] = useState<{
    app: string
    anchor: Element | null
  } | null>(null)
  const app = target?.kind === 'app' && !target.draft ? target.label : null

  return (
    <ContextMenu.Root
      onOpenChange={(open) => {
        if (!open) setTarget(null)
      }}
    >
      <ContextMenu.Trigger
        className={className}
        onContextMenuCapture={(e) => {
          const el = (e.target as HTMLElement).closest('[data-node-id]')
          const id = el?.getAttribute('data-node-id')
          const node = id ? nodes.get(id) : undefined
          if (!node) {
            e.preventDefault()
            e.stopPropagation()
            return
          }
          setTarget(node)
        }}
      >
        {children}
      </ContextMenu.Trigger>
      <ContextMenu.Portal>
        <ContextMenu.Positioner className="isolate z-50">
          <ContextMenu.Popup
            aria-label={t('menu.label', { name: target?.label ?? '' })}
            className="z-50 min-w-44 menu-surface motion-overlay rounded-container p-1 text-sm text-popover-foreground outline-hidden"
          >
            {target ? (
              <>
                <ContextMenu.Item
                  className={ITEM}
                  onClick={() => onOpen(target.id)}
                >
                  <ArrowUpRightGlassIcon aria-hidden="true" />
                  {t('menu.open')}
                </ContextMenu.Item>
                {app && failure?.(target.id) !== undefined ? (
                  <ContextMenu.Item
                    className={ITEM}
                    onClick={() =>
                      void navigate({
                        to: '/apps/$name/logs',
                        params: { name: app },
                        search: {
                          tab: 'search',
                          ...failureWindow(failure(target.id) || undefined),
                        },
                      })
                    }
                  >
                    <TriangleAlertGlassIcon aria-hidden="true" />
                    {t('menu.logsAtFailure')}
                  </ContextMenu.Item>
                ) : null}
                {app && onQuick ? (
                  <ContextMenu.Item
                    className={ITEM}
                    onClick={() => onQuick(target.id)}
                  >
                    <ZapGlassIcon aria-hidden="true" />
                    {t('menu.quick')}
                  </ContextMenu.Item>
                ) : null}
                {app ? (
                  <>
                    <ContextMenu.Item
                      className={ITEM}
                      onClick={() => onOpen(target.id, 'logs')}
                    >
                      <TerminalGlassIcon aria-hidden="true" />
                      {t('menu.logs')}
                    </ContextMenu.Item>
                    <ContextMenu.Item
                      className={ITEM}
                      onClick={() =>
                        setPeek({
                          app,
                          anchor: document.querySelector(
                            `[data-node-id="${CSS.escape(target.id)}"]`,
                          ),
                        })
                      }
                    >
                      <TerminalGlassIcon aria-hidden="true" />
                      {t('menu.peekLogs')}
                    </ContextMenu.Item>
                    <ContextMenu.Item
                      className={ITEM}
                      onClick={() =>
                        void navigate({
                          to: '/apps/$name/deploys',
                          params: { name: app },
                        })
                      }
                    >
                      <RocketGlassIcon aria-hidden="true" />
                      {t('menu.deploy')}
                    </ContextMenu.Item>
                    <ContextMenu.Item
                      className={ITEM}
                      disabled={restart.isPending}
                      onClick={() =>
                        restart.mutate(app, {
                          onSuccess: () =>
                            toast.add({
                              title: t('menu.restarted', { name: app }),
                              type: 'success',
                            }),
                          onError: (err) =>
                            toast.add({
                              title: t('menu.restartFailed'),
                              description: err.message,
                              type: 'error',
                            }),
                        })
                      }
                    >
                      <RotateCwGlassIcon aria-hidden="true" />
                      {t('menu.restart')}
                    </ContextMenu.Item>
                  </>
                ) : null}
                {app || (target.kind === 'database' && !target.draft) ? (
                  <ContextMenu.Item
                    className={ITEM}
                    onClick={() =>
                      void (app
                        ? navigate({
                            to: '/apps/$name/deploy-settings',
                            params: { name: app },
                          })
                        : navigate({
                            to: '/databases/$name',
                            params: { name: target.label },
                          }))
                    }
                  >
                    <SettingsGlassIcon aria-hidden="true" />
                    {t('menu.settings')}
                  </ContextMenu.Item>
                ) : null}
              </>
            ) : null}
          </ContextMenu.Popup>
        </ContextMenu.Positioner>
      </ContextMenu.Portal>
      {peek ? (
        <InfraCanvasLogPeek
          app={peek.app}
          anchor={peek.anchor}
          onClose={() => setPeek(null)}
        />
      ) : null}
    </ContextMenu.Root>
  )
}

// ref: 13d93c6835d1
