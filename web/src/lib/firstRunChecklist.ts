import {
  guideStep,
  showGuideEntryPoints,
  type SetupGuide,
  type SetupGuideStepId,
} from './setupGuide'

export type ChecklistState = 'done' | 'todo' | 'skipped'

export interface ChecklistItem {
  stepId: SetupGuideStepId
  state: ChecklistState
  href: string
}

export interface FirstRunChecklist {
  items: ChecklistItem[]
  done: number
  total: number
}

function stateOf(
  s: NonNullable<ReturnType<typeof guideStep>>,
): ChecklistState | null {
  if (s.state === 'done') return 'done'
  if (s.state === 'skipped') return 'skipped'
  if (s.state === 'not_applicable') return null
  return 'todo'
}

// The backup row shows the target until one exists, then the first run.
function backupStepId(guide: SetupGuide): SetupGuideStepId {
  const target = guideStep(guide, 'backup_target')
  const first = guideStep(guide, 'first_backup')
  if (target && target.state !== 'done') return 'backup_target'
  return first ? 'first_backup' : 'backup_target'
}

/** buildFirstRunChecklist picks deploy, domain, backup and alert steps from the real guide, or null when there is nothing left to show. */
export function buildFirstRunChecklist(
  guide: SetupGuide | undefined,
  steps?: SetupGuideStepId[],
): FirstRunChecklist | null {
  if (!guide || !showGuideEntryPoints(guide)) return null
  const base: SetupGuideStepId[] = [
    'first_app',
    'app_domain',
    backupStepId(guide),
    'notifications',
  ]
  // A mode picks steps by name; the backup row still follows the target state.
  const ids = steps
    ? steps.map((s) => (s === 'first_backup' ? backupStepId(guide) : s))
    : base
  const items: ChecklistItem[] = []
  for (const id of ids) {
    const step = guideStep(guide, id)
    const state = step ? stateOf(step) : null
    if (step && state) items.push({ stepId: id, state, href: step.href })
  }
  const done = items.filter((i) => i.state !== 'todo').length
  if (items.length === 0 || done === items.length) return null
  return { items, done, total: items.length }
}
