import type { OnboardingIntent } from '../../lib/onboardingRun'

export type OnboardingStepId =
  | 'intent'
  | 'profile'
  | 'server'
  | 'timezone'
  | 'address'
  | 'app'
  | 'live'
  | 'bring'
  | 'tour'
  | 'extras'
  | 'finish'
  | 'email'
  | 'git'
  | 'signin'
  | 'extensions'
  | 'twofactor'
  | 'backups'
  | 'notifications'
  | 'updates'
  | 'invite'
  | 'cli'
  | 'agent'
  | 'usage'
  | 'preferences'

export type OnboardingGroup =
  | 'you'
  | 'server'
  | 'app'
  | 'extras'
  | 'connect'
  | 'protect'
  | 'team'
  | 'finish'

/** The progress header names groups, so it stays readable however many steps there are. */
const STEP_GROUPS: Record<OnboardingStepId, OnboardingGroup> = {
  intent: 'you',
  profile: 'you',
  server: 'server',
  timezone: 'server',
  address: 'server',
  app: 'app',
  live: 'app',
  bring: 'app',
  tour: 'app',
  extras: 'extras',
  email: 'connect',
  git: 'connect',
  signin: 'connect',
  extensions: 'connect',
  twofactor: 'protect',
  backups: 'protect',
  notifications: 'protect',
  updates: 'protect',
  invite: 'team',
  cli: 'team',
  agent: 'team',
  usage: 'team',
  preferences: 'team',
  finish: 'finish',
}

/** Where the picture of a step stands; full lets it fill the card behind a title and one action. */
export type StageLayout = 'art-left' | 'art-right' | 'full'

// The side changes with the part, so the hub and the screens it opens hold still and a new part is felt.
const GROUP_SIDES: Record<OnboardingGroup, StageLayout> = {
  you: 'art-left',
  server: 'art-right',
  app: 'art-left',
  extras: 'art-right',
  connect: 'art-right',
  protect: 'art-right',
  team: 'art-right',
  finish: 'art-left',
}

/** Steps with one thing to turn on: once it is on, there is nothing left to fill in. */
const ONE_SWITCH_STEPS: readonly OnboardingStepId[] = [
  'email',
  'git',
  'signin',
  'twofactor',
  'backups',
  'notifications',
  'updates',
]

/** isMoment tells whether a step opens as a full picture instead of its form. */
export function isMoment(
  step: OnboardingStepId,
  done?: ReadonlySet<OnboardingStepId>,
): boolean {
  return (
    step === 'live' ||
    step === 'finish' ||
    (ONE_SWITCH_STEPS.includes(step) && (done?.has(step) ?? false))
  )
}

export function stepLayout(
  step: OnboardingStepId,
  moment: boolean,
): StageLayout {
  return moment ? 'full' : GROUP_SIDES[STEP_GROUPS[step]]
}

/** groupSteps keeps the order of the path and joins neighbours of one group. */
export function groupSteps(
  steps: readonly OnboardingStepId[],
): { group: OnboardingGroup; steps: OnboardingStepId[] }[] {
  const groups: { group: OnboardingGroup; steps: OnboardingStepId[] }[] = []
  for (const step of steps) {
    const last = groups.at(-1)
    if (last?.group === STEP_GROUPS[step]) last.steps.push(step)
    else groups.push({ group: STEP_GROUPS[step], steps: [step] })
  }
  return groups
}

/** Good to have, in groups: opened from the hub and back to it, never walked through in a row. */
export const OPTIONAL_STEPS: readonly OnboardingStepId[] = [
  'email',
  'git',
  'signin',
  'extensions',
  'twofactor',
  'backups',
  'notifications',
  'updates',
  'invite',
  'cli',
  'agent',
  'usage',
  'preferences',
]

const pathTo = (
  ...core: readonly OnboardingStepId[]
): readonly OnboardingStepId[] => [...core, 'extras', 'finish']

// The deploy ends on the running app; the hub of optional steps comes after that.
const DEPLOY_PATH = pathTo(
  'intent',
  'profile',
  'server',
  'timezone',
  'address',
  'app',
  'live',
)

/** What each answer to the first question leads through. */
export const INTENT_PATHS: Record<
  OnboardingIntent,
  readonly OnboardingStepId[]
> = {
  code: DEPLOY_PATH,
  ready: DEPLOY_PATH,
  hosted: pathTo('intent', 'profile', 'server', 'timezone', 'address', 'bring'),
  look: pathTo('intent', 'profile', 'tour'),
}

/** withoutLive drops the screen of the running app while this run has deployed none. */
export function withoutLive(
  path: readonly OnboardingStepId[],
  hasApp: boolean,
): readonly OnboardingStepId[] {
  return hasApp ? path : path.filter((s) => s !== 'live')
}

export const MEMBER_STEPS: readonly OnboardingStepId[] = [
  'profile',
  'preferences',
  'tour',
]

/** Steps that can wait; the button says so until they are done. */
export const SKIPPABLE_STEPS: readonly OnboardingStepId[] = [
  'timezone',
  'address',
  'app',
  'bring',
  ...OPTIONAL_STEPS,
]

/** placeOnPath is the stop a step belongs to: the hub for the screens it opens, nothing for a step this path leaves out. */
export function placeOnPath(
  path: readonly OnboardingStepId[],
  step: string,
): OnboardingStepId | undefined {
  const own = path.find((s) => s === step)
  if (own) return own
  return OPTIONAL_STEPS.some((s) => s === step)
    ? path.find((s) => s === 'extras')
    : undefined
}

/** resumeStep maps the server's current_step to a known step; anything else starts at the first. */
export function resumeStep(
  path: readonly OnboardingStepId[],
  current: string | undefined,
): OnboardingStepId {
  return path.find((s) => s === current) ?? path[0] ?? 'profile'
}
