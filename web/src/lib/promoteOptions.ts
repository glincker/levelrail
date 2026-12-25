import type { PromotePreviewResource } from '../types/promote'

export interface PromoteOptions {
  includeEnv: boolean
  force: boolean
  overrideSoak: boolean
  overrideFreeze: boolean
  overrideReason: string
}

export const EMPTY_PROMOTE_OPTIONS: PromoteOptions = {
  includeEnv: false,
  force: false,
  overrideSoak: false,
  overrideFreeze: false,
  overrideReason: '',
}

// A scheduled promotion takes no override: soak and freeze are judged when it runs, blockers stop it now.
export function promoteScheduleReady(preview: PromotePreviewResource): boolean {
  return (preview.blockers?.length ?? 0) === 0
}

// Whether the current option choices satisfy the preview's blockers and freeze.
export function promoteOptionsReady(
  preview: PromotePreviewResource,
  o: PromoteOptions,
): boolean {
  if ((preview.blockers?.length ?? 0) > 0 && !o.force) return false
  if ((preview.soak?.remaining_seconds ?? 0) > 0 && !o.overrideSoak) {
    return false
  }
  if (preview.frozen && (!o.overrideFreeze || o.overrideReason.trim() === '')) {
    return false
  }
  return true
}
