// Types and pure helpers for the Get started hub (internal/setupguide).

export type SetupGuideStepId =
  | 'secure_admin'
  | 'sign_in_recovery'
  | 'security_review'
  | 'public_address'
  | 'git_provider'
  | 'connect_node'
  | 'first_app'
  | 'access'
  | 'first_database'
  | 'connect_agent'
  | 'app_domain'
  | 'dns'
  | 'tls'
  | 'backup_target'
  | 'first_backup'
  | 'verified_restore'
  | 'notifications'
  | 'teammate'
  | 'upgrades'
  | 'onboarding'

export type SetupGuideState =
  'todo' | 'in_progress' | 'done' | 'skipped' | 'not_applicable'

export type SetupGuideReason =
  | 'tls_terminated_upstream'
  | 'proxy_mode'
  | 'unavailable'
  | 'http_only'
  | 'no_alert_rule'
  | 'certificates_pending'
  | 'acme_disabled'
  | 'marked_done'
  | 'access_incomplete'

export interface SetupGuideStep {
  id: SetupGuideStepId
  title: string
  state: SetupGuideState
  optional: boolean
  estimate_minutes: number
  href: string
  blocked_by?: SetupGuideStepId[]
  reason?: SetupGuideReason
  progress?: { done: number; total: number }
  manual?: boolean
}

export interface SetupGuide {
  steps: SetupGuideStep[]
  ready_percent: number
  done: number
  total: number
  next_step?: SetupGuideStepId
  complete: boolean
  hidden: boolean
  server_address?: string
  milestone?: string
  next_milestone?: string
}

export type SetupGuideOverride = 'skipped' | 'done' | 'todo'

/** isOpen is true while a step still wants the operator's attention. */
export function isOpen(step: SetupGuideStep): boolean {
  return step.state === 'todo' || step.state === 'in_progress'
}

// Each of these ends in a route that only a root user may call.
const ROOT_STEPS: ReadonlySet<SetupGuideStepId> = new Set([
  'access',
  'sign_in_recovery',
  'security_review',
  'public_address',
  'git_provider',
  'connect_node',
  'dns',
  'tls',
  'first_backup',
  'verified_restore',
  'upgrades',
])

/** canActOnStep is false for a step only a root user can finish. */
export function canActOnStep(id: SetupGuideStepId, isRoot: boolean): boolean {
  return isRoot || !ROOT_STEPS.has(id)
}

/** guideStep finds one step by id. */
export function guideStep(
  guide: SetupGuide | undefined,
  id: SetupGuideStepId,
): SetupGuideStep | undefined {
  return guide?.steps.find((s) => s.id === id)
}

/** showGuideEntryPoints decides whether the sidebar item, chip and hints appear. */
export function showGuideEntryPoints(guide: SetupGuide | undefined): boolean {
  return guide !== undefined && !guide.hidden && !guide.complete
}

/** stepGroups splits the list into the focus step, the rest to do, and settled steps. */
export function stepGroups(guide: SetupGuide): {
  next: SetupGuideStep | undefined
  todo: SetupGuideStep[]
  settled: SetupGuideStep[]
} {
  const next = guide.steps.find((s) => s.id === guide.next_step)
  const todo = guide.steps.filter((s) => isOpen(s) && s.id !== next?.id)
  const settled = guide.steps.filter((s) => !isOpen(s))
  return { next, todo, settled }
}

/** ESSENTIAL_STEPS is the "Ship your first app" group: the deploy and its domain come before any server hardening. */
export const ESSENTIAL_STEPS: readonly SetupGuideStepId[] = [
  'first_app',
  'app_domain',
]

/** PRODUCTION_FIRST orders the "Make it production ready" group; unlisted steps keep the server order after these. */
const PRODUCTION_FIRST: readonly SetupGuideStepId[] = [
  'onboarding',
  'access',
  'public_address',
  'secure_admin',
  'git_provider',
]

/** essentialSplit separates the ship-your-first-app steps from the production-ready ones; every step lands in exactly one list. */
export function essentialSplit(guide: SetupGuide): {
  essential: SetupGuideStep[]
  more: SetupGuideStep[]
} {
  const essential = ESSENTIAL_STEPS.flatMap((id) => {
    const step = guideStep(guide, id)
    return step ? [step] : []
  })
  const rank = (s: SetupGuideStep) => {
    const at = PRODUCTION_FIRST.indexOf(s.id)
    return at === -1 ? PRODUCTION_FIRST.length : at
  }
  const more = guide.steps
    .filter((s) => !ESSENTIAL_STEPS.includes(s.id))
    .sort((a, b) => rank(a) - rank(b))
  return { essential, more }
}

// Milestones that make up "first app", in order; later ones (backups) are not part of it.
const FIRST_APP_MILESTONES = [
  'install_done',
  'https_on',
  'first_domain',
  'first_app_deployed',
] as const

/** firstAppProgress is the "2 of 4" count toward the first running app, or null when the server sends none or the app is already live. */
export function firstAppProgress(
  guide: SetupGuide | undefined,
): { done: number; total: number } | null {
  const at = FIRST_APP_MILESTONES.findIndex((m) => m === guide?.milestone)
  if (at === -1 || at === FIRST_APP_MILESTONES.length - 1) return null
  return { done: at + 1, total: FIRST_APP_MILESTONES.length }
}

/** stepCount is the "3 of 6" figure: settled steps over all steps, never a stuck percentage. */
export function stepCount(guide: SetupGuide | undefined): {
  done: number
  total: number
  percent: number
} {
  const total = guide?.total ?? 0
  const done = guide?.done ?? 0
  return { done, total, percent: total > 0 ? (done / total) * 100 : 0 }
}

// Guide hrefs may carry a query and hash that the router takes apart.
export function stepLink(href: string): {
  to: string
  search?: Record<string, string>
  hash?: string
} {
  const url = new URL(href, 'http://guide.invalid')
  const search = Object.fromEntries(url.searchParams)
  return {
    to: url.pathname,
    ...(url.search ? { search } : {}),
    ...(url.hash ? { hash: url.hash.slice(1) } : {}),
  }
}
