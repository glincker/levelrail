// The server sends fixed English reasons and notes; map them to i18n keys by text.
import type { AccessOption } from '../queries/accessSetup'

/** passing returns a check's detail when it passed, else an empty string. */
export function passing(option: AccessOption, id: string): string {
  const c = option.checks.find((x) => x.id === id)
  return c?.state === 'ok' ? c.detail : ''
}

/** dashboardTarget is the host the dashboard URL should move to for this option. */
export function dashboardTarget(option: AccessOption): string {
  if (option.mode === 'domain') return passing(option, 'domain')
  return passing(option, 'public_hostname').split(', ')[0] ?? ''
}

const WHY_KEYS = {
  'you are signed in to the dashboard at this host through the Cloudflare tunnel':
    'signedInTunnel',
  'you are signed in to the dashboard at this host': 'signedIn',
  'the Cloudflare tunnel routes this hostname to this server and no app uses it':
    'tunnelRoute',
} as const

const NOTE_KEYS = {
  'open the dashboard over https at the detected host to set the dashboard URL, so sign-in there is proven first':
    'signInFirst',
  'passkeys registered on the old dashboard address will not work on the new one':
    'passkeys',
} as const

const APPS_BASE_WHY = /^(\d+) apps already use hostnames under this domain/

export type WhyKey =
  | { key: (typeof WHY_KEYS)[keyof typeof WHY_KEYS] }
  | { key: 'appsShare'; count: number }

/** whyKey returns the translation key for a change reason, or null to show it as sent. */
export function whyKey(why: string): WhyKey | null {
  const shared = APPS_BASE_WHY.exec(why)
  if (shared) return { key: 'appsShare', count: Number(shared[1]) }
  return why in WHY_KEYS
    ? { key: WHY_KEYS[why as keyof typeof WHY_KEYS] }
    : null
}

/** noteKey returns the translation key for a suggestion note, or null. */
export function noteKey(note: string) {
  return note in NOTE_KEYS ? NOTE_KEYS[note as keyof typeof NOTE_KEYS] : null
}

// ref: fb952aa1333d
