import type { AppListEntry } from '../types/appDetail'
import { guideStep, type SetupGuide } from './setupGuide'

export type FirstRunNextKey = 'domain' | 'backup' | 'alert'

export interface FirstRunNextState {
  hasDomain?: boolean
  hasBackup?: boolean
  hasAlert?: boolean
}

export interface FirstRunNextStep {
  key: FirstRunNextKey
  done: boolean
  /** True for the first step not yet done: the one primary call to action. */
  primary: boolean
}

const ORDER: readonly FirstRunNextKey[] = ['domain', 'backup', 'alert']

/** firstRunNextSteps lists domain, backup, alert in order; an empty list means everything is done and the card hides. */
export function firstRunNextSteps(
  state: FirstRunNextState | null | undefined,
): FirstRunNextStep[] {
  const done: Record<FirstRunNextKey, boolean> = {
    domain: state?.hasDomain === true,
    backup: state?.hasBackup === true,
    alert: state?.hasAlert === true,
  }
  if (ORDER.every((key) => done[key])) return []
  const first = ORDER.find((key) => !done[key])
  return ORDER.map((key) => ({ key, done: done[key], primary: key === first }))
}

/** nextRunState reads the app's own domains and the shared setup guide; it never invents a value. */
export function nextRunState(
  app: Pick<AppListEntry, 'domains'> | undefined,
  guide: SetupGuide | undefined,
): FirstRunNextState {
  const settled = (id: Parameters<typeof guideStep>[1]) =>
    guideStep(guide, id)?.state === 'done'
  return {
    hasDomain: (app?.domains ?? []).length > 0,
    hasBackup: settled('backup_target') || settled('first_backup'),
    hasAlert: settled('notifications'),
  }
}

// ref: e5beb34f7de6
