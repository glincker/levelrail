import '@/styles/orgBanner.css'

// Banner and accent ids mirror the server allowlists (store.OrgBannerPresets,
// store.OrgAccentPresets); the art lives in styles/orgBanner.css under data-org-banner
// and data-org-accent, so adding a preset is one id here plus one CSS block.
export const ORG_BANNER_IDS = [
  'default',
  'aurora',
  'dusk',
  'grid',
  'topo',
  'mesh',
  'sunrise',
  'slate',
  'forest',
  'ocean',
  'ember',
] as const
export const ORG_ACCENT_IDS = [
  'blue',
  'green',
  'violet',
  'amber',
  'rose',
  'teal',
  'slate',
] as const

export type OrgBannerId = (typeof ORG_BANNER_IDS)[number]
export type OrgAccentId = (typeof ORG_ACCENT_IDS)[number]

// Unknown or missing ids (older server, new preset) fall back to the defaults.
export function resolveBanner(id: string | undefined): OrgBannerId {
  return ORG_BANNER_IDS.find((b) => b === id) ?? 'default'
}

export function resolveAccent(id: string | undefined): OrgAccentId {
  return ORG_ACCENT_IDS.find((a) => a === id) ?? 'blue'
}
