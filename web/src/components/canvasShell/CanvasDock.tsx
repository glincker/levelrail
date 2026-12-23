import { Link, useRouterState } from '@tanstack/react-router'
import {
  FolderKanbanGlassIcon,
  GlobeGlassIcon,
  ServerGlassIcon,
  UserGlassIcon,
  LayoutGridGlassIcon,
  LayoutDashboardGlassIcon,
  MapPinGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useShellMode } from '../../hooks/useViewMode'

const DOCK_BUTTON =
  'inline-flex size-10 max-md:size-11 items-center justify-center rounded-lg text-muted-foreground outline-hidden transition-colors hover:bg-foreground/[0.06] hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none [&_svg]:size-5'

interface DockEntry {
  key: string
  to: string
  prefix: string
  icon: UiIcon
}

const ENTRIES: DockEntry[] = [
  {
    key: 'projects',
    to: '/projects',
    prefix: '/projects',
    icon: FolderKanbanGlassIcon,
  },
  {
    key: 'dashboards',
    to: '/dashboards',
    prefix: '/dashboards',
    icon: LayoutDashboardGlassIcon,
  },
  { key: 'servers', to: '/nodes', prefix: '/nodes', icon: ServerGlassIcon },
  // Labelled from the common nav strings, like the sidebar.
  { key: 'fleet-map', to: '/map', prefix: '/map', icon: MapPinGlassIcon },
  { key: 'domains', to: '/domains', prefix: '/domains', icon: GlobeGlassIcon },
  {
    key: 'account',
    to: '/settings/account',
    prefix: '/settings',
    icon: UserGlassIcon,
  },
]

// Floating dock: bottom left on desktop, a bottom bar under 768px.
export function CanvasDock() {
  const t = useUntypedNamespaceT('canvas')
  const tc = useUntypedNamespaceT('common')
  const { setMode } = useShellMode()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  return (
    <nav
      aria-label={t('shell.dock.label')}
      data-hud-slot="left-rail"
      className="fixed inset-x-0 bottom-0 z-40 flex items-center justify-around border-t border-border bg-card px-2 py-1.5 md:inset-x-auto md:bottom-4 md:left-4 md:flex-col md:justify-start md:gap-1 md:rounded-xl md:border md:p-1.5 md:shadow-lg"
    >
      {ENTRIES.map(({ key, to, prefix, icon: Icon }) => {
        const active = pathname === prefix || pathname.startsWith(`${prefix}/`)
        const label =
          key === 'fleet-map'
            ? tc('shell.nav.fleet-map')
            : t(`shell.dock.${key}`)
        return (
          <Tooltip key={key}>
            <TooltipTrigger
              render={
                <Link
                  to={to}
                  aria-label={label}
                  aria-current={active ? 'page' : undefined}
                  className={cn(
                    DOCK_BUTTON,
                    active && 'bg-state-accent/10 text-foreground',
                  )}
                />
              }
            >
              <Icon aria-hidden="true" />
            </TooltipTrigger>
            <TooltipContent side="right">{label}</TooltipContent>
          </Tooltip>
        )
      })}
      <Tooltip>
        <TooltipTrigger
          render={
            <button
              type="button"
              aria-label={t('shell.dock.classic')}
              onClick={() => {
                setMode('classic')
              }}
              className={DOCK_BUTTON}
            />
          }
        >
          <LayoutGridGlassIcon aria-hidden="true" />
        </TooltipTrigger>
        <TooltipContent side="right">{t('shell.dock.classic')}</TooltipContent>
      </Tooltip>
      {/* The dev toolkit button lands here in development builds. */}
      <div data-dev-slot="" className="contents" />
    </nav>
  )
}

// ref: 13b997c96cdd
