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
import { nodeKeys, useCordonNode, useUncordonNode } from '../queries/nodes'
import { domainKeys, type Domain } from '../queries/domains'
import type { AppDetail } from '../types/appDetail'
import type { NodeResource } from '../types/nodeDetail'
import { usePaletteAppActions } from './usePaletteAppActions'
import { useExperimentalFeatures } from './useExperimental'
import { useShellMode } from './useViewMode'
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

// Actions for the page being viewed, built from the registry in lib/palettePageActions.ts.
export function usePalettePageActions(): PaletteItem[] {
  const viewItems = useViewModeItems()
  const pageItems = usePageResourceActions()
  const shellItems = useShellModeItems()
  const boardItems = useCanvasBoardItems()
  const projectItems = useProjectItems()
  return React.useMemo(
    () => [
      ...shellItems,
      ...boardItems,
      ...projectItems,
      ...viewItems,
      ...pageItems,
    ],
    [shellItems, boardItems, projectItems, viewItems, pageItems],
  )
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

function usePageResourceActions(): PaletteItem[] {
  const { t } = useTranslation('palette')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { restartApp, redeployApp } = usePaletteAppActions()
  const cordon = useCordonNode()
  const uncordon = useUncordonNode()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const page = pageResource(pathname)
  const kind = page?.kind
  const id = page?.id

  return React.useMemo<PaletteItem[]>(() => {
    if (!kind || !id) return []
    const node =
      kind === 'node'
        ? queryClient.getQueryData<NodeResource>(nodeKeys.detail(id))
        : undefined
    const image =
      kind === 'app'
        ? queryClient.getQueryData<AppDetail>(appKeys.detail(id))?.image
        : undefined
    const domainApp =
      kind === 'domain'
        ? queryClient
            .getQueryData<Domain[]>(domainKeys.all)
            ?.find((d) => d.domain === id)?.service_name
        : undefined
    const specs = pageActionSpecs(kind, {
      resource: id,
      schedulable: node?.schedulable,
      domainApp,
    })
    const onDone = (title: string) => toast.add({ title, type: 'success' })
    const onFail = (e: Error) => toast.add({ title: e.message, type: 'error' })

    const run = (spec: PageActionSpec): (() => void) => {
      switch (spec.kind) {
        case 'restart':
          return () => {
            restartApp(id)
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
    navigate,
    restartApp,
    redeployApp,
    cordon,
    uncordon,
  ])
}

// ref: dda9800b5857
