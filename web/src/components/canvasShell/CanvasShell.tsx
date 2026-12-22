import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { Link, Outlet, useRouterState } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { ChevronDownGlassIcon, SearchGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLinkItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { DelayedFallback } from '../ui/delayed-fallback'
import { MAIN_CONTENT_ID } from '../shell/SkipLink'
import { NotificationCenter } from '../shell/NotificationCenter'
import { BrandWordmark } from '../BrandWordmark'
import { projectListQueryOptions } from '../../queries/projects'
import { useProjectsGroups } from '../../queries/projectGroups'
import { ProjectGroupFilter } from '../projectGroups/ProjectGroupFilter'
import { filterByGroup, groupNames } from '../projectGroups/groupFilter'
import { CanvasAccountMenu } from './CanvasAccountMenu'
import { CanvasDock } from './CanvasDock'
import { useCanvasImmersive } from './useCanvasImmersive'
import { TruncatedText } from '@/components/ui/TruncatedText'

// The sheet chunk loads only once a node is opened.
const ResourceSheetHost = lazy(() =>
  import('./ResourceSheet').then((m) => ({ default: m.ResourceSheetHost })),
)

const TABS = ['architecture', 'observability', 'logs', 'settings'] as const

function projectIdOf(pathname: string): string | undefined {
  return /^\/projects\/([^/]+)/.exec(pathname)?.[1]
}

function ProjectSwitcher({ id }: { id: string }) {
  const t = useUntypedNamespaceT('canvas')
  const projects = useQuery(projectListQueryOptions()).data ?? []
  const current = projects.find((p) => p.id === id)
  const [open, setOpen] = useState(false)
  const [group, setGroup] = useState('')
  // Groups load once the menu opens, so the shell stays cheap.
  const byProject = useProjectsGroups(
    projects.map((p) => p.id),
    open,
  )
  const names = useMemo(() => groupNames(byProject), [byProject])
  const shown = filterByGroup(projects, byProject, group)
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger
        aria-label={t('shell.top.switchProject')}
        className="inline-flex h-9 max-md:min-h-11 max-w-48 items-center gap-1 rounded-md px-1.5 max-sm:max-w-24 sm:px-2 sm:gap-1.5 text-sm font-medium outline-hidden hover:bg-foreground/[0.06] focus-visible:ring-2 focus-visible:ring-ring"
      >
        <TruncatedText
          as="span"
          text={current?.name ?? id}
          className="truncate"
        />
        <ChevronDownGlassIcon aria-hidden="true" className="size-4 shrink-0" />
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="start"
        className="max-h-80 w-56 overflow-y-auto"
      >
        {names.length > 0 ? (
          <div className="p-1">
            <ProjectGroupFilter
              names={names}
              value={group}
              onChange={setGroup}
            />
          </div>
        ) : null}
        {shown.map((p) => (
          <DropdownMenuLinkItem
            key={p.id}
            render={<Link to="/projects/$id" params={{ id: p.id }} />}
          >
            {p.name}
          </DropdownMenuLinkItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function ProjectTabs({ id }: { id: string }) {
  const t = useUntypedNamespaceT('canvas')
  const active = useRouterState({
    select: (s) =>
      ((s.location.search as Record<string, unknown>).tab as string) ||
      'architecture',
  })
  const nav = useRef<HTMLElement>(null)
  // A narrow bar scrolls, so keep the current tab in view.
  useEffect(() => {
    nav.current
      ?.querySelector<HTMLElement>('[aria-current="page"]')
      ?.scrollIntoView?.({ inline: 'nearest', block: 'nearest' })
  }, [active])
  return (
    <nav
      ref={nav}
      aria-label={t('shell.top.tabs')}
      className="flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto overscroll-x-contain [scrollbar-width:none] [&::-webkit-scrollbar]:hidden max-sm:[mask-image:linear-gradient(to_right,black_calc(100%-1.5rem),transparent)]"
    >
      {TABS.map((tab) => (
        <Link
          key={tab}
          to="/projects/$id"
          params={{ id }}
          search={{ tab } as never}
          aria-current={active === tab ? 'page' : undefined}
          className={cn(
            'shrink-0 whitespace-nowrap rounded-md px-2.5 py-1.5 text-sm text-muted-foreground outline-hidden max-sm:px-2 max-md:py-3 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring',
            active === tab && 'bg-state-accent/10 text-foreground',
          )}
        >
          {t(`shell.tabs.${tab}`)}
        </Link>
      ))}
    </nav>
  )
}

// Canvas mode shell: slim top bar and a floating dock; classic pages render in the Outlet unchanged.
export function CanvasShell({ onSearch }: { onSearch: () => void }) {
  const t = useUntypedNamespaceT('canvas')
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const projectId = projectIdOf(pathname)
  const immersive = useCanvasImmersive(projectId)
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex h-12 shrink-0 items-center gap-3 max-sm:gap-1.5 overflow-hidden border-b border-border bg-background px-3">
        <Link
          to="/projects"
          aria-label={t('shell.top.home')}
          className="shrink-0 rounded-md outline-hidden focus-visible:ring-2 focus-visible:ring-ring max-sm:hidden"
        >
          <BrandWordmark width={84} height={28} />
        </Link>
        {projectId ? (
          <>
            <ProjectSwitcher id={projectId} />
            <ProjectTabs id={projectId} />
          </>
        ) : (
          <span className="text-sm font-medium">{t('shell.top.projects')}</span>
        )}
        <div className="ml-auto flex shrink-0 items-center gap-1">
          <Button
            variant="ghost"
            size="icon"
            aria-label={t('shell.top.search')}
            onClick={onSearch}
          >
            <SearchGlassIcon aria-hidden="true" />
          </Button>
          <NotificationCenter />
          <CanvasAccountMenu />
        </div>
      </header>
      <main
        id={MAIN_CONTENT_ID}
        tabIndex={-1}
        className={cn(
          'relative min-h-0 flex-1 outline-none',
          immersive
            ? 'overflow-hidden md:pr-(--sheet-dock,0px)'
            : 'overflow-y-auto px-4 pt-4 pb-24 md:px-6 md:pb-6 md:pl-20',
        )}
      >
        <Suspense fallback={<DelayedFallback />}>
          <Outlet />
        </Suspense>
      </main>
      <Suspense fallback={null}>
        <ResourceSheetHost />
      </Suspense>
      <CanvasDock />
    </div>
  )
}

// ref: db29902528b9
