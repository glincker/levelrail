import { parseGoDuration } from '@/lib/goDuration'
import type {
  InstanceSessionPolicy,
  InstanceSessionPolicyInput,
  SessionOnLimit,
  SessionPolicy,
  SessionPolicyInput,
} from '@/queries/sessionPolicy'

export const MINUTE = 60_000
export const HOUR = 60 * MINUTE
export const DAY = 24 * HOUR

/** The server's own bounds, so a mistake shows before the request. */
export const LIFETIME_RANGE = { min: 15 * MINUTE, max: 90 * DAY }
export const IDLE_RANGE = { min: 5 * MINUTE, max: 90 * DAY }
export const REMEMBER_RANGE = { min: DAY, max: 90 * DAY }
export const NOTICE_RANGE = { min: MINUTE, max: HOUR }
export const SESSIONS_MAX = 1000

export type ProfileId = 'relaxed' | 'balanced' | 'strict'
export const PROFILE_IDS: ProfileId[] = ['relaxed', 'balanced', 'strict']

/** Durations are milliseconds; 0 is off and NaN is an unfinished custom value. */
export interface TeamDraft {
  idle: number
  lifetime: number
  sessions: number
  onLimit: SessionOnLimit
  mfa: boolean
  networks: string[]
}

export interface InstanceDraft {
  idle: number
  lifetime: number
  remember: number
  rememberIdle: number
  sessions: number
  notice: number
}

type TeamProfile = Omit<TeamDraft, 'networks'>

// Networks are the one thing no profile can guess, so a profile leaves them alone.
export const TEAM_PROFILES: Record<ProfileId, TeamProfile> = {
  relaxed: {
    idle: DAY,
    lifetime: 30 * DAY,
    sessions: 0,
    onLimit: 'evict_oldest',
    mfa: false,
  },
  balanced: {
    idle: 8 * HOUR,
    lifetime: 7 * DAY,
    sessions: 5,
    onLimit: 'evict_oldest',
    mfa: false,
  },
  strict: {
    idle: 30 * MINUTE,
    lifetime: 8 * HOUR,
    sessions: 2,
    onLimit: 'evict_oldest',
    mfa: true,
  },
}

export const INSTANCE_PROFILES: Record<ProfileId, InstanceDraft> = {
  relaxed: {
    idle: DAY,
    lifetime: 7 * DAY,
    remember: 90 * DAY,
    rememberIdle: 30 * DAY,
    sessions: 0,
    notice: 5 * MINUTE,
  },
  // The server's defaults.
  balanced: {
    idle: 8 * HOUR,
    lifetime: DAY,
    remember: 30 * DAY,
    rememberIdle: 7 * DAY,
    sessions: 0,
    notice: 5 * MINUTE,
  },
  strict: {
    idle: 30 * MINUTE,
    lifetime: 8 * HOUR,
    remember: 0,
    rememberIdle: 7 * DAY,
    sessions: 3,
    notice: 5 * MINUTE,
  },
}

/** Which profile the draft equals, or null once a field was changed by hand. */
export function matchProfile<T extends object>(
  profiles: Record<ProfileId, T>,
  draft: T,
): ProfileId | null {
  return (
    PROFILE_IDS.find((id) =>
      Object.entries(profiles[id]).every(
        ([key, value]) => draft[key as keyof T] === value,
      ),
    ) ?? null
  )
}

export function matchInstanceProfile(draft: InstanceDraft): ProfileId | null {
  // With keeping off, its idle limit changes nothing.
  return matchProfile(
    INSTANCE_PROFILES,
    draft.remember === 0
      ? { ...draft, rememberIdle: INSTANCE_PROFILES.strict.rememberIdle }
      : draft,
  )
}

const ms = (go: string) => parseGoDuration(go) ?? 0

/** Whole minutes as a Go duration; empty means off. */
export function toGo(value: number): string {
  if (!(value > 0)) return ''
  return value % HOUR === 0 ? `${value / HOUR}h` : `${value / MINUTE}m`
}

export function teamDraftOf(policy?: SessionPolicy): TeamDraft {
  // A team without a policy starts from the recommendation, not from empty fields.
  if (!policy) return { ...TEAM_PROFILES.balanced, networks: [] }
  return {
    idle: ms(policy.idle_timeout),
    lifetime: ms(policy.max_lifetime),
    sessions: policy.max_concurrent_sessions,
    onLimit: policy.on_limit,
    mfa: policy.require_mfa,
    networks: policy.ip_allowlist,
  }
}

export function teamInputOf(d: TeamDraft): SessionPolicyInput {
  return {
    idle_timeout: toGo(d.idle),
    max_lifetime: toGo(d.lifetime),
    max_concurrent_sessions: d.sessions,
    on_limit: d.onLimit,
    require_mfa: d.mfa,
    ip_allowlist: d.networks,
  }
}

export function instanceDraftOf(p: InstanceSessionPolicy): InstanceDraft {
  return {
    idle: ms(p.idle_timeout),
    lifetime: ms(p.max_lifetime),
    remember: p.remember_days * DAY,
    rememberIdle: ms(p.remember_idle ?? ''),
    sessions: p.max_concurrent_sessions,
    notice: ms(p.expiry_notice),
  }
}

export function instanceInputOf(d: InstanceDraft): InstanceSessionPolicyInput {
  return {
    idle_timeout: toGo(d.idle),
    max_lifetime: toGo(d.lifetime),
    remember_days: Math.round(d.remember / DAY),
    // An unfinished value in the hidden field must not be saved as "no limit".
    ...(Number.isNaN(d.rememberIdle)
      ? {}
      : { remember_idle: toGo(d.rememberIdle) }),
    max_concurrent_sessions: d.sessions,
    expiry_notice: toGo(d.notice),
  }
}

export interface Range {
  min: number
  max: number
}

/** True for a usable value; `optional` also accepts 0 (off). */
export function inRange(value: number, range: Range, optional = false) {
  if (optional && value === 0) return true
  return value >= range.min && value <= range.max
}

/** The shorter of two limits, where 0 means there is none. */
export function stricter(a: number, b: number): number {
  if (!(a > 0)) return b > 0 ? b : 0
  return b > 0 ? Math.min(a, b) : a
}

/** "8 hours" or "7 days": one unit, hours up to a day, since people think of a session in hours. */
export function formatSpan(value: number, locale: string): string {
  const [amount, unit] =
    value % DAY === 0 && value > DAY
      ? [value / DAY, 'day']
      : value % HOUR === 0
        ? [value / HOUR, 'hour']
        : [Math.round(value / MINUTE), 'minute']
  return new Intl.NumberFormat(locale, {
    style: 'unit',
    unit,
    unitDisplay: 'long',
  }).format(amount)
}
