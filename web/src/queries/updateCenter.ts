import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export const UPDATE_CLASSES = [
  'platform',
  'agents',
  'os',
  'databases',
  'images',
  'templates',
] as const
export const UPDATE_RISKS = ['high', 'medium', 'unknown', 'low'] as const

export type UpdateClassId = (typeof UPDATE_CLASSES)[number]
export type UpdateRisk = (typeof UPDATE_RISKS)[number]
export type UpdateStatus =
  'pending' | 'up_to_date' | 'unknown' | 'none' | 'no_access'
export type UpdateUndoKind =
  'restore_point' | 'backup' | 'redeploy_previous' | 'none' | 'unknown'

export type UpdateBackupState = 'yes' | 'no' | 'no_data' | 'unknown'

export interface UpdateItem {
  id: string
  name: string
  current?: string
  target?: string
  risk: UpdateRisk
  detail?: string
  undo: { kind: UpdateUndoKind; note: string }
  link: string
  backup: { state: UpdateBackupState; at?: string }
  can_apply?: boolean
  bulk?: boolean
  skip?: string
}

export interface UpdateClass {
  class: UpdateClassId
  status: UpdateStatus
  pending: number
  unknown: number
  checked: number
  risk?: UpdateRisk
  note?: string
  link: string
  items: UpdateItem[]
  checked_at?: string
}

export interface UpdateCenter {
  classes: UpdateClass[]
  pending_total: number
  unknown_total: number
}

export async function fetchUpdateCenter(): Promise<UpdateCenter> {
  const res = await fetch('/api/v1/update-center')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch update center failed: ${res.status}`),
    )
  }
  return (await res.json()) as UpdateCenter
}

export const updateCenterKey = ['update-center'] as const

export const updateCenterQueryOptions = queryOptions({
  queryKey: updateCenterKey,
  queryFn: fetchUpdateCenter,
})

export function useUpdateCenter() {
  return useQuery(updateCenterQueryOptions)
}

// ref: 702137f8f149
