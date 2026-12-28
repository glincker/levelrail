/** Where a new app comes from; static sites live in Pages so they are not a view. */
export const SOURCE_CHOICES = [
  'git',
  'template',
  'image',
  'import',
  'sample',
] as const
export type SourceChoice = (typeof SOURCE_CHOICES)[number]

export const WIZARD_STEPS = ['source', 'findings', 'review'] as const
export type WizardStep = (typeof WIZARD_STEPS)[number]

export const MORE_WAYS = [
  'image',
  'compose',
  'run',
  'site',
  'computer',
  'k8s',
  'file',
] as const
// "none" keeps a closed form closed on reload instead of reopening the default.
export type MoreWay = (typeof MORE_WAYS)[number] | 'none'

/** The New app page state that a URL can carry. */
export interface NewAppView {
  from?: SourceChoice
  step: WizardStep
  way?: MoreWay
  q?: string
}

export type NewAppViewPatch = Partial<
  Record<keyof NewAppView, string | undefined>
>

/** Route-level setter; replace keeps typing and small toggles out of history. */
export type SetNewAppView = (
  patch: NewAppViewPatch,
  opts?: { replace?: boolean },
) => void

export const MAX_QUERY_LENGTH = 80

function oneOf<T extends string>(
  list: readonly T[],
  v: string | undefined,
): T | undefined {
  return list.find((x) => x === v)
}

/** Unknown or malformed values fall back to defaults; nothing here throws. */
export function parseNewAppView(search: Record<string, string>): NewAppView {
  const way = search.way === 'none' ? 'none' : oneOf(MORE_WAYS, search.way)
  const q = search.q?.trim().slice(0, MAX_QUERY_LENGTH)
  return {
    from: oneOf(SOURCE_CHOICES, search.from),
    step: oneOf(WIZARD_STEPS, search.step) ?? 'source',
    way,
    q: q ? q : undefined,
  }
}

/**
 * Applies a patch to the raw search, dropping defaults so a plain
 * /apps/new stays clean. Params outside the view are kept as they are.
 */
export function applyNewAppView(
  prev: Record<string, string>,
  patch: NewAppViewPatch,
): Record<string, string> {
  const next: Record<string, string> = { ...prev }
  for (const [k, v] of Object.entries(patch)) {
    if (v === undefined || v === '' || (k === 'step' && v === 'source')) {
      delete next[k]
    } else {
      next[k] = v
    }
  }
  return next
}

// ref: f00f2f2b3d4b
