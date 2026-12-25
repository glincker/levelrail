// DEV only: which onboarding screen ?preview=onboarding&step=N shows. Kept free of React so install.ts stays small.
import type { OnboardingRun } from '../lib/onboardingRun'
import type { OnboardingArtId } from '../components/onboarding/stepIcons'

export interface PreviewScene {
  label: string
  step: OnboardingArtId
  run: OnboardingRun
  /** Shows the short flow of an invited user. */
  member?: boolean
  /** Shows the light sign in of everyone who has an account. */
  returning?: boolean
  /** Starts with outgoing email set up and one earlier invite. */
  mail?: boolean
}

const app = { name: 'jellyfin', at: 0 }

export const PREVIEW_SCENES: readonly PreviewScene[] = [
  { label: 'Create admin', step: 'account', run: {} },
  { label: 'What to run', step: 'intent', run: {} },
  { label: 'Profile', step: 'profile', run: { intent: 'ready' } },
  { label: 'Server check', step: 'server', run: { intent: 'ready' } },
  { label: 'Address', step: 'address', run: { intent: 'ready' } },
  { label: 'Ready made app', step: 'app', run: { intent: 'ready' } },
  { label: 'App from code', step: 'app', run: { intent: 'code' } },
  { label: 'App is live', step: 'finish', run: { intent: 'ready', app } },
  { label: 'Finish, no app', step: 'finish', run: { intent: 'look' } },
  { label: 'Move in', step: 'bring', run: { intent: 'hosted' } },
  { label: 'Tour', step: 'tour', run: { intent: 'look' } },
  { label: 'Sign-in', step: 'signin', run: { intent: 'ready', app } },
  { label: 'Email', step: 'email', run: { intent: 'ready', app } },
  { label: 'Backups', step: 'backups', run: { intent: 'ready', app } },
  { label: 'Preferences', step: 'preferences', run: { intent: 'ready', app } },
  { label: 'Usage', step: 'usage', run: { intent: 'ready', app } },
  { label: 'Git', step: 'git', run: { intent: 'ready', app } },
  { label: 'Extensions', step: 'extensions', run: { intent: 'ready', app } },
  { label: 'Two-factor', step: 'twofactor', run: { intent: 'ready', app } },
  {
    label: 'Notifications',
    step: 'notifications',
    run: { intent: 'ready', app },
  },
  { label: 'Updates', step: 'updates', run: { intent: 'ready', app } },
  { label: 'Invite', step: 'invite', run: { intent: 'ready', app } },
  { label: 'Command line', step: 'cli', run: { intent: 'ready', app } },
  { label: 'AI tool', step: 'agent', run: { intent: 'ready', app } },
  { label: 'Invited user', step: 'profile', run: {}, member: true },
  { label: 'Return sign in', step: 'signin', run: {}, returning: true },
  // Last, so the numbers of the other scenes stay what they were.
  { label: 'App goes live', step: 'live', run: { intent: 'ready', app } },
  {
    label: 'Invite by email',
    step: 'invite',
    run: { intent: 'ready', app },
    mail: true,
  },
  {
    label: 'Protect and extend',
    step: 'extras',
    run: { intent: 'ready', app },
  },
]

/** previewScene is the zero based scene of a preview address, or null for a normal page. */
export function previewScene(search: string): number | null {
  const params = new URLSearchParams(search)
  if (params.get('preview') !== 'onboarding') return null
  const n = Math.trunc(Number(params.get('step') ?? 1)) || 1
  return Math.min(Math.max(n, 1), PREVIEW_SCENES.length) - 1
}

/** An in-memory stand-in, so a preview never touches the session or settings this browser keeps. */
export function memoryStorage(seed: Record<string, string> = {}): Storage {
  const map = new Map(Object.entries(seed))
  return {
    get length() {
      return map.size
    },
    clear: () => map.clear(),
    getItem: (k) => map.get(k) ?? null,
    key: (i) => [...map.keys()][i] ?? null,
    removeItem: (k) => void map.delete(k),
    setItem: (k, v) => void map.set(k, String(v)),
  }
}

// ref: 5a9368e5e27c
