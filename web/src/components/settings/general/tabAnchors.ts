export const GENERAL_TABS = [
  'overview',
  'preferences',
  'branding',
  'storage',
  'security',
] as const

export type GeneralTab = (typeof GENERAL_TABS)[number]

export const TAB_HASH_PREFIX = 'tab-'

// Every anchor that links have ever pointed at on this page, by the tab that holds it.
const ANCHORS: Record<string, GeneralTab> = {
  platform: 'overview',
  health: 'overview',
  'settings-health': 'overview',
  features: 'overview',
  mode: 'preferences',
  deploy: 'preferences',
  appearance: 'preferences',
  branding: 'branding',
  storage: 'storage',
  docker: 'storage',
  volumes: 'storage',
  certificates: 'security',
  secrets: 'security',
  'key-policy': 'security',
}

export function tabForHash(hash: string): GeneralTab | undefined {
  if (hash.startsWith(TAB_HASH_PREFIX)) {
    const name = hash.slice(TAB_HASH_PREFIX.length)
    return GENERAL_TABS.find((tab) => tab === name)
  }
  return Object.hasOwn(ANCHORS, hash) ? ANCHORS[hash] : undefined
}
