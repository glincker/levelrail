import { copyText } from '@/lib/clipboard'
import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  FolderGlassIcon,
  LayoutDashboardGlassIcon,
  LockGlassIcon,
  LockOpenGlassIcon,
  ZapGlassIcon,
} from '@thesvg/ui-react'
import { toast } from '@/components/ui/toast'
import {
  pageActionSpecs,
  pageResource,
  type PageActionSpec,
} from '../lib/palettePageActions'
import { chordFor } from '../components/shell/navModel'
import type { PaletteItem } from '../components/commandPaletteData'
import { appKeys } from '../queries/apps'
import { databaseKeys } from '../queries/databases'
import { triggerBackup } from '../queries/backupHistory'
import { engineHasBackups } from '../lib/databaseCatalog'
import type { DatabaseResource } from '../types/databaseDetail'
import { nodeKeys, useCordonNode, useUncordonNode } from '../queries/nodes'
import { domainKeys, type Domain } from '../queries/domains'
import type { AppDetail } from '../types/appDetail'
import type { NodeResource } from '../types/nodeDetail'
import { usePaletteAppActions } from './usePaletteAppActions'
import { useCanDeploy } from './useCanDeploy'
import { dashboardPathFor, normalizeViewContext } from '../lib/viewContext'
import { useExperimentalFeatures } from './useExperimental'
import { useShellMode } from './useViewMode'
import { recordRecentNode } from '../lib/paletteRecents'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { putViewMode } from '../queries/viewMode'
import { projectListQueryOptions } from '../queries/projects'
import { projectGroupKeys, type ProjectGroup } from '../queries/projectGroups'
import { groupJumps } from '../lib/paletteProjects'
import {
  surfaceOfPath,
  VIEW_PARAM,
  writeDeviceViewMode,
  type ViewMode,
} from '../lib/viewMode'
import { staticSitesQueryOptions } from '../queries/staticSites'
import { domainUrl } from '../components/overview/useAppUrl'
import { ingressSettingsQueryOptions } from '../queries/domains'

// Actions for the page being viewed, built from the registry in lib/palettePageActions.ts.
export function usePalettePageActions(): PaletteItem[] {
  const viewItems = useViewModeItems()
  const pageItems = usePageResourceActions()
  const shellItems = useShellModeItems()
  const boardItems = useCanvasBoardItems()
  const projectItems = useProjectItems()
  const nodeItems = useCanvasNodeActions()
  return React.useMemo(() => {
    const all = [
      ...shellItems,
      ...boardItems,
      ...projectItems,
      ...viewItems,
      ...pageItems,
      ...nodeItems,
    ]
    // The same verb on the same command must appear once, keeping the first (gated) row.
    const seen = new Set<string>()
    return all.filter((i) => {
      if (!i.subtitle) return true
      const sig = `${i.label}|${i.subtitle}`
      if (seen.has(sig)) return false
      seen.add(sig)
      return true
    })
  }, [shellItems, boardItems, projectItems, viewItems, pageItems, nodeItems])
}

// Whole-site switch between Classic and Canvas, shown on every page.
function useShellModeItems(): PaletteItem[] {
  const t = useUntypedNamespaceT('canvas')
  const { mode, setMode, available } = useShellMode()
  return React.useMemo<PaletteItem[]>(() => {
    if (!available) return []
    const next = mode === 'canvas' ? 'classic' : 'canvas'
    return [
      {
        key: `page-action-shell-${next}`,
        label: t(
          next === 'canvas' ? 'shell.switchToCanvas' : 'shell.switchToClassic',
        ),
        group: 'Page actions',
        icon: <ZapGlassIcon size="1.4em" />,
        noHistory: true,
        run: () => {
          setMode(next)
        },
      },
    ]
  }, [available, mode, setMode, t])
}

// Filter the wall to a group from anywhere. Groups come from the cache only,
// so opening the palette never fetches.
function useProjectItems(): PaletteItem[] {
  const t = useUntypedNamespaceT('canvas')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  // Cache only: the palette must not fetch just by opening.
  const projects = useQuery({
    ...projectListQueryOptions(),
    enabled: false,
  }).data
  return React.useMemo<PaletteItem[]>(() => {
    if (!projects) return []
    const byProject: Record<string, ProjectGroup[]> = {}
    for (const p of projects) {
      byProject[p.id] =
        queryClient.getQueryData<ProjectGroup[]>(projectGroupKeys.list(p.id)) ??
        []
    }
    return groupJumps(byProject, t('palette.projectsInGroup')).map((j) => ({
      key: j.key,
      label: j.label,
      keywords: j.keywords,
      group: 'Navigate',
      icon: <FolderGlassIcon size="1.4em" />,
      run: () => {
        void navigate({
          to: '/projects',
          search: { group: j.group } as never,
        })
      },
    }))
  }, [projects, queryClient, navigate, t])
}

// Canvas has no sidebar, so the dashboards page is reachable from here.
function useCanvasBoardItems(): PaletteItem[] {
  const { t } = useTranslation()
  const { mode } = useShellMode()
  const navigate = useNavigate()
  return React.useMemo<PaletteItem[]>(() => {
    if (mode !== 'canvas') return []
    return [
      {
        key: 'page-action-dashboards',
        label: t('shell.nav.dashboard'),
        group: 'Page actions',
        icon: <LayoutDashboardGlassIcon size="1.4em" />,
        run: () => {
          void navigate({ to: '/dashboards' })
        },
      },
    ]
  }, [mode, navigate, t])
}

// "See in canvas mode" and "See in dashboard mode" on project and topology pages.
function useViewModeItems(): PaletteItem[] {
  const { t } = useTranslation('palette')
  const navigate = useNavigate()
  const canvasOn = useExperimentalFeatures().includes('canvas')
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const surface = surfaceOfPath(pathname)
  return React.useMemo<PaletteItem[]>(() => {
    if (!surface || !canvasOn) return []
    const to = (mode: ViewMode) => () => {
      writeDeviceViewMode(surface, mode)
      void navigate({
        to: '.',
        search: ((prev: Record<string, unknown>) => ({
          ...prev,
          [VIEW_PARAM]: mode,
        })) as never,
        replace: true,
      })
      void putViewMode(surface, mode).catch(() => undefined)
    }
    return (['canvas', 'dashboard'] as const).map((mode) => ({
      key: `page-action-view-${mode}`,
      label: t(`viewMode.${mode}`),
      subtitle: `lrail auth ui view-mode set ${surface} ${mode}`,
      group: 'Page actions',
      icon: <ZapGlassIcon size="1.4em" />,
      hint: ['V'],
      noHistory: true,
      run: to(mode),
    }))
  }, [surface, canvasOn, navigate, t])
}

// The palette input steals focus on open, so remember the last focused map card.
let focusedCanvasNode: string | null = null
const focusListeners = new Set<() => void>()
function onDocFocusIn(e: FocusEvent) {
  const el = e.target instanceof Element ? e.target : null
  const id = el?.closest('[data-node-id]')?.getAttribute('data-node-id') ?? null
  if (
    id === null &&
    el?.closest('[role="dialog"],[role="combobox"],[role="listbox"]')
  )
    return
  if (id === focusedCanvasNode) return
  focusedCanvasNode = id
  if (id) recordRecentNode(id)
  focusListeners.forEach((l) => l())
}
function subscribeFocusedNode(l: () => void) {
  if (focusListeners.size === 0) {
    document.addEventListener('focusin', onDocFocusIn)
  }
  focusListeners.add(l)
  return () => {
    focusListeners.delete(l)
    if (focusListeners.size === 0) {
      document.removeEventListener('focusin', onDocFocusIn)
    }
  }
}
const getFocusedNode = () => focusedCanvasNode

// Actions for the Canvas node in the `node` search param, else the focused map card.
function useCanvasNodeActions(): PaletteItem[] {
  const { t } = useTranslation('palette')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { restartApp, redeployApp } = usePaletteAppActions()
  const canDeploy = useCanDeploy()
  const search = useRouterState({ select: (s) => s.location.search })
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const focusedNode = React.useSyncExternalStore(
    subscribeFocusedNode,
    getFocusedNode,
    () => null,
  )
  const nodeParam = (search as Record<string, unknown>).node ?? focusedNode
  const onResourcePage = pageResource(pathname) !== null
  // Only an app node offers a URL to copy, so nothing else reads the ports.
  const { data: ingress } = useQuery({
    ...ingressSettingsQueryOptions(),
    enabled: typeof nodeParam === 'string' && nodeParam.startsWith('app:'),
  })
  React.useEffect(() => {
    const ctx = normalizeViewContext({ node: nodeParam })
    if (ctx.node) recordRecentNode(ctx.node)
  }, [nodeParam])

  return React.useMemo<PaletteItem[]>(() => {
    const ctx = normalizeViewContext({ node: nodeParam })
    const base = dashboardPathFor({ node: ctx.node })
    const [kind, ...rest] = (ctx.node ?? '').split(':')
    const name = rest.join(':')
    if (!base || !name || onResourcePage) return []
    const isApp = kind === 'app'
    const app = isApp
      ? queryClient.getQueryData<AppDetail>(appKeys.detail(name))
      : undefined
    const domain = app?.domains?.[0]
    const group = 'Page actions'
    const icon = <ZapGlassIcon size="1.4em" />
    const item = (
      id: string,
      cli: string,
      run: () => void,
      confirm?: boolean,
    ): PaletteItem => ({
      key: `node-action-${id}`,
      label: t(`nodeActions.${id}` as 'nodeActions.logs', { name }),
      subtitle: cli,
      group,
      icon,
      confirm,
      noHistory: true,
      run,
    })
    const out: PaletteItem[] = []
    if (isApp && canDeploy) {
      out.push(
        item(
          'restart',
          `lrail apps restart ${name}`,
          () => {
            restartApp(name)
          },
          true,
        ),
      )
      if (app?.image) {
        const image = app.image
        out.push(
          item(
            'redeploy',
            `lrail apps deploy ${name}`,
            () => {
              redeployApp(name, image)
            },
            true,
          ),
        )
      }
    }
    // A server has no logs route, only its node page.
    if (kind !== 'server') {
      out.push(
        item(
          'logs',
          `lrail ${isApp ? 'apps' : 'databases'} logs ${name}`,
          () => {
            void navigate({ to: `${base}/logs` as never })
          },
        ),
      )
    }
    if (domain) {
      out.push(
        item('copyUrl', domain, () => {
          void copyText(domainUrl(domain, ingress), undefined, {
            title: t('nodeActions.copied'),
          })
        }),
      )
    }
    out.push(
      item('classic', base, () => {
        void navigate({ to: base as never })
      }),
    )
    return out
  }, [
    nodeParam,
    onResourcePage,
    queryClient,
    canDeploy,
    t,
    navigate,
    restartApp,
    redeployApp,
    ingress,
  ])
}

function usePageResourceActions(): PaletteItem[] {
  const { t } = useTranslation('palette')
  const tDatabases = useUntypedNamespaceT('databases')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { restartApp, redeployApp, stopApp, startApp } = usePaletteAppActions()
  const cordon = useCordonNode()
  const uncordon = useUncordonNode()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const page = pageResource(pathname)
  const kind = page?.kind
  const id = page?.id
  const sites = useQuery({
    ...staticSitesQueryOptions(),
    retry: false,
    enabled: kind === 'app',
  }).data
  const isStatic = sites?.some((s) => s.name === id) ?? false

  return React.useMemo<PaletteItem[]>(() => {
    if (!kind || !id) return []
    const node =
      kind === 'node'
        ? queryClient.getQueryData<NodeResource>(nodeKeys.detail(id))
        : undefined
    const app =
      kind === 'app'
        ? queryClient.getQueryData<AppDetail>(appKeys.detail(id))
        : undefined
    const image = app?.image
    const domainApp =
      kind === 'domain'
        ? queryClient
            .getQueryData<Domain[]>(domainKeys.all)
            ?.find((d) => d.domain === id)?.service_name
        : undefined
    const cached =
      kind === 'database'
        ? queryClient.getQueryData<DatabaseResource>(databaseKeys.detail(id))
        : undefined
    // External and still-provisioning databases have no container to act on.
    const database =
      cached && !cached.external && !cached.provision_state ? cached : undefined
    const backupTarget =
      database && !database.suspended && engineHasBackups(database.engine)
        ? database.backup_target_id
        : undefined
    const specs = pageActionSpecs(kind, {
      resource: id,
      schedulable: node?.schedulable,
      domainApp,
      suspended: database ? Boolean(database.suspended) : app?.suspended,
      isStatic,
      backupReady: Boolean(backupTarget),
    })
    const onDone = (title: string) => toast.add({ title, type: 'success' })
    const onFail = (e: Error) => toast.add({ title: e.message, type: 'error' })

    const run = (spec: PageActionSpec): (() => void) => {
      switch (spec.kind) {
        case 'restart':
          return () => {
            restartApp(id)
          }
        case 'stop':
          return () => {
            stopApp(id)
          }
        case 'start':
          return () => {
            startApp(id)
          }
        case 'backup':
          return () => {
            if (!backupTarget) return
            triggerBackup(id, { target_id: backupTarget }).then(
              () => onDone(tDatabases('detail.backupStarted', { name: id })),
              onFail,
            )
          }
        case 'redeploy':
          return () => {
            if (image) redeployApp(id, image)
          }
        case 'cordon':
          return () =>
            cordon.mutate(id, {
              onSuccess: () => onDone(t('pageActions.cordoned', { name: id })),
              onError: onFail,
            })
        case 'uncordon':
          return () =>
            uncordon.mutate(id, {
              onSuccess: () =>
                onDone(t('pageActions.uncordoned', { name: id })),
              onError: onFail,
            })
        case 'navigate':
          return () => {
            if (!spec.to) return
            const name = kind === 'domain' ? 'domain' : 'name'
            const search =
              kind === 'domain'
                ? { app: domainApp ?? '', ...spec.search }
                : spec.search
            void navigate({
              to: spec.to,
              params: { [name]: id },
              search,
              hash: spec.hash,
            })
          }
      }
    }

    return specs
      .filter((s) => s.kind !== 'redeploy' || image)
      .map((spec) => ({
        key: `page-action-${kind}-${spec.id}`,
        label: t(`pageActions.${spec.labelKey}` as 'pageActions.restart', {
          name: id,
        }),
        subtitle: spec.cli.replace('{name}', id),
        group: 'Page actions',
        icon:
          spec.kind === 'cordon' ? (
            <LockGlassIcon size="1.4em" />
          ) : spec.kind === 'uncordon' ? (
            <LockOpenGlassIcon size="1.4em" />
          ) : (
            <ZapGlassIcon size="1.4em" />
          ),
        hint: spec.chordTo ? chordFor(spec.chordTo) : undefined,
        confirm: spec.confirm,
        noHistory: true,
        run: run(spec),
      }))
  }, [
    kind,
    id,
    queryClient,
    t,
    tDatabases,
    navigate,
    restartApp,
    redeployApp,
    stopApp,
    startApp,
    isStatic,
    cordon,
    uncordon,
  ])
}

// ref: dda9800b5857
