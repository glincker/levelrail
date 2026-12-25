import { useQuery } from '@tanstack/react-query'
import { previewTargetOf } from '../lib/previewSource'
import { appGroupQueryOptions } from '../queries/appGroup'

/** The app whose previews the page of name shows. Falls back to name when the group cannot be read. */
export function usePreviewTarget(name: string): {
  target: string
  pending: boolean
} {
  const group = useQuery(appGroupQueryOptions(name))
  return { target: previewTargetOf(name, group.data), pending: group.isPending }
}

// ref: aa2655e1dad1
