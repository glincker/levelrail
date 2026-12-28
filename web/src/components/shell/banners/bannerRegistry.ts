import type { ReactNode } from 'react'
import type { Tone } from '@/components/kit/tone'

// Most urgent first. The first two may share the shell as two rows.
const TIERS = ['decision', 'outage', 'lockout', 'warning', 'info'] as const
export type BannerTier = (typeof TIERS)[number]

interface BannerEntry {
  tier: BannerTier
  /** False means no dismiss control is ever drawn, whatever the caller passes. */
  dismissible: boolean
}

// Every shell banner is listed here; order inside a tier is the tie break.
export const BANNERS = {
  signInApproval: { tier: 'decision', dismissible: false },
  signInCode: { tier: 'decision', dismissible: false },
  deviceLogin: { tier: 'decision', dismissible: false },
  sessionExpiry: { tier: 'decision', dismissible: false },
  connection: { tier: 'outage', dismissible: true },
  restart: { tier: 'outage', dismissible: true },
  docker: { tier: 'outage', dismissible: true },
  disk: { tier: 'outage', dismissible: true },
  emergencyLock: { tier: 'lockout', dismissible: false },
  accountRecovery: { tier: 'lockout', dismissible: true },
  announcement: { tier: 'warning', dismissible: true },
  upgrade: { tier: 'warning', dismissible: false },
  maintenanceActive: { tier: 'warning', dismissible: false },
  domainMaintenance: { tier: 'warning', dismissible: false },
  vacation: { tier: 'warning', dismissible: false },
  staleData: { tier: 'warning', dismissible: false },
  maintenanceUpcoming: { tier: 'info', dismissible: true },
  twoFactor: { tier: 'info', dismissible: true },
  resolvedLogins: { tier: 'info', dismissible: false },
  resolvedLogin: { tier: 'info', dismissible: true },
  installApp: { tier: 'info', dismissible: true },
  canvasOffer: { tier: 'info', dismissible: true },
  localMode: { tier: 'info', dismissible: false },
} as const satisfies Record<string, BannerEntry>

export type BannerKind = keyof typeof BANNERS

const KIND_ORDER = Object.keys(BANNERS) as BannerKind[]

export interface NoticeSpec {
  kind: BannerKind
  /** Tells apart several notices of one kind, such as one per domain. */
  instance?: string
  tone: Tone
  icon: ReactNode
  /** The one line. Also what screen readers hear when it takes the slot. */
  text: string
  /** Short live value beside the line, such as a code or a countdown. */
  extra?: ReactNode
  /** The primary action. */
  action?: ReactNode
  /** Long text and secondary actions, one tap away from the row. */
  details?: ReactNode
  /** Must be read without opening anything, so it sits under the row. */
  note?: ReactNode
  onDismiss?: () => void
  dismissLabel?: string
}

export function noticeId(spec: Pick<NoticeSpec, 'kind' | 'instance'>): string {
  return spec.instance ? `${spec.kind}:${spec.instance}` : spec.kind
}

export function isUrgent(kind: BannerKind): boolean {
  const { tier } = BANNERS[kind]
  return tier === 'decision' || tier === 'outage'
}

function rank(kind: BannerKind): number {
  return (
    TIERS.indexOf(BANNERS[kind].tier) * KIND_ORDER.length +
    KIND_ORDER.indexOf(kind)
  )
}

/** Splits the notices into at most two rows and the rest. The second row needs both to be urgent. */
export function arrangeNotices<T extends Pick<NoticeSpec, 'kind'>>(
  specs: readonly T[],
): { shown: T[]; rest: T[] } {
  const sorted = [...specs].sort((a, b) => rank(a.kind) - rank(b.kind))
  const rows = sorted.slice(0, 2).every((s) => isUrgent(s.kind)) ? 2 : 1
  return { shown: sorted.slice(0, rows), rest: sorted.slice(rows) }
}

// ref: fc973f978ec1
