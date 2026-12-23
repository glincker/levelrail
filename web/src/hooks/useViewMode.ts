import { useCallback, useSyncExternalStore } from 'react'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useIsMobile } from '@/hooks/use-mobile'
import { useExperimentalFeatures } from './useExperimental'
import { unfold } from '../lib/unfoldTransition'
import {
  putShellMode,
  putViewMode,
  viewModeQueryOptions,
} from '../queries/viewMode'
import {
  parseShellMode,
  parseViewMode,
  readDeviceShellMode,
  readDeviceViewModes,
  resolveShellMode,
  SHELL_CHANGE_EVENT,
  SHELL_PARAM,
  writeDeviceShellMode,
  type ShellMode,
  nextViewSearch,
  resolveViewMode,
  VIEW_PARAM,
  writeDeviceViewMode,
  type ViewMode,
  type ViewSurface,
} from '../lib/viewMode'

// Topology has always been a canvas, so only the project page defaults to the dashboard.
const SURFACE_DEFAULT: Record<ViewSurface, ViewMode> = {
  project: 'dashboard',
  infra: 'canvas',
}

export function useViewMode(surface: ViewSurface) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const isMobile = useIsMobile()
  const available = useExperimentalFeatures().includes('canvas')
  const account = useQuery(viewModeQueryOptions())
  const search = useRouterState({
    select: (s) => s.location.search as Record<string, unknown>,
  })
  const url = parseViewMode(search[VIEW_PARAM])
  const accountMode = account.data?.available
    ? account.data.modes[surface]
    : undefined
  const resolved = resolveViewMode({
    url,
    account: accountMode,
    device: readDeviceViewModes()[surface],
    fallback: SURFACE_DEFAULT[surface],
    canvasAvailable: available,
  })
  // The topology page keeps its canvas when the switch is off; project pages fall back to the list.
  const mode: ViewMode = !available && surface === 'infra' ? 'canvas' : resolved

  const setMode = useCallback(
    (next: ViewMode) => {
      unfold(next === 'canvas' ? 'canvas' : 'classic', () => {
        writeDeviceViewMode(surface, next)
        void navigate({
          to: '.',
          search: ((prev: Record<string, unknown>) =>
            nextViewSearch(prev, next)) as never,
          replace: true,
        })
      })
      void putViewMode(surface, next)
        .then(() =>
          queryClient.invalidateQueries({
            queryKey: viewModeQueryOptions().queryKey,
          }),
        )
        .catch(() => undefined)
    },
    [navigate, queryClient, surface],
  )

  return {
    mode,
    setMode,
    available,
    showSwitch: available && !isMobile,
    isMobile,
  }
}

function subscribeShell(cb: () => void) {
  window.addEventListener(SHELL_CHANGE_EVENT, cb)
  window.addEventListener('storage', cb)
  return () => {
    window.removeEventListener(SHELL_CHANGE_EVENT, cb)
    window.removeEventListener('storage', cb)
  }
}

// Classic or Canvas for the whole site; the account copy follows the device copy on switch.
export function useShellMode() {
  const queryClient = useQueryClient()
  const available = useExperimentalFeatures().includes('canvas')
  const account = useQuery(viewModeQueryOptions())
  const search = useRouterState({
    select: (s) => s.location.search as Record<string, unknown>,
  })
  const device = useSyncExternalStore(
    subscribeShell,
    () => readDeviceShellMode() ?? '',
    () => '',
  )
  const mode = resolveShellMode({
    url: parseShellMode(search[SHELL_PARAM]),
    account: account.data?.available ? account.data.shell : undefined,
    device: parseShellMode(device),
    canvasAvailable: available,
  })
  const setMode = useCallback(
    (next: ShellMode) => {
      unfold(next, () => {
        // The account copy wins over the device one, so update it at once.
        queryClient.setQueryData(viewModeQueryOptions().queryKey, (prev) =>
          prev?.available ? { ...prev, shell: next } : prev,
        )
        writeDeviceShellMode(next)
      })
      void putShellMode(next)
        .then(() =>
          queryClient.invalidateQueries({
            queryKey: viewModeQueryOptions().queryKey,
          }),
        )
        .catch(() => undefined)
    },
    [queryClient],
  )
  // accountShell is undefined until the account answers or while no shell was ever saved.
  const accountLoaded = account.data !== undefined
  const accountShell = account.data?.available ? account.data.shell : undefined
  return { mode, setMode, available, accountLoaded, accountShell }
}

// ref: a39618734615
