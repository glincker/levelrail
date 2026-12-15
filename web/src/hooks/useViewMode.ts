import { useCallback } from 'react'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useIsMobile } from '@/hooks/use-mobile'
import { useExperimentalFeatures } from './useExperimental'
import { putViewMode, viewModeQueryOptions } from '../queries/viewMode'
import {
  parseViewMode,
  readDeviceViewModes,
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
      writeDeviceViewMode(surface, next)
      void navigate({
        to: '.',
        search: ((prev: Record<string, unknown>) => ({
          ...prev,
          [VIEW_PARAM]: next,
        })) as never,
        replace: true,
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

// ref: a39618734615
