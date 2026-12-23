export const ADMIN_STEPS = [
  'profile',
  'preferences',
  'usage',
  'server',
  'address',
  'signin',
  'email',
  'backups',
  'finish',
] as const

export const MEMBER_STEPS = ['profile', 'preferences', 'tour'] as const

export type OnboardingStepId =
  (typeof ADMIN_STEPS)[number] | (typeof MEMBER_STEPS)[number]

export const OPTIONAL_STEPS: readonly OnboardingStepId[] = [
  'signin',
  'email',
  'backups',
]

/** Steps that offer "Skip this step" until the server shows them set up. */
export const SKIPPABLE_STEPS: readonly OnboardingStepId[] = [
  'address',
  ...OPTIONAL_STEPS,
]

/** stepIndex maps the server's current_step to a position; unknown ids start at the first step. */
export function stepIndex(
  steps: readonly OnboardingStepId[],
  current: string | undefined,
): number {
  const at = steps.findIndex((s) => s === current)
  return at === -1 ? 0 : at
}
