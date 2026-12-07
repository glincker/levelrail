import { getDemoInfo } from './demoStore'

// Central poll cadences so the dashboard load can be tuned in one place.
// Env only seeds the defaults; hidden tabs are already skipped by react-query.
export type PollTier = 'live' | 'active' | 'steady' | 'idle'

const DEFAULTS: Record<PollTier, number> = {
  live: 5_000,
  active: 15_000,
  steady: 30_000,
  idle: 60_000,
}

const ENV_KEYS: Record<PollTier, string> = {
  live: 'VITE_POLL_LIVE_MS',
  active: 'VITE_POLL_ACTIVE_MS',
  steady: 'VITE_POLL_STEADY_MS',
  idle: 'VITE_POLL_IDLE_MS',
}

export function resolveTierMs(
  tier: PollTier,
  env: Record<string, unknown> = import.meta.env,
): number {
  const raw = Number(env[ENV_KEYS[tier]])
  return Number.isFinite(raw) && raw >= 1_000 ? raw : DEFAULTS[tier]
}

// While the change stream is live, polls of the lists it covers are only a fallback.
let streamHealthy = false

export function setChangeStreamHealthy(healthy: boolean): void {
  streamHealthy = healthy
}

// What the server announced on the stream: topics it nudges this caller for on every write,
// and the slow poll that backs them. Null means no ping yet, so the build time factor applies.
interface StreamPolicy {
  liveTopics: ReadonlySet<string>
  fallbackMs: number | null
}
let policy: StreamPolicy = { liveTopics: new Set(), fallbackMs: null }

export function setStreamPolicy(next: Partial<StreamPolicy>): void {
  policy = { ...policy, ...next }
}

export function resolveStreamFactor(
  env: Record<string, unknown> = import.meta.env,
): number {
  const raw = Number(env.VITE_POLL_STREAM_FACTOR)
  return Number.isFinite(raw) && raw >= 1 ? raw : 4
}

// The public demo asks for slower polling; a real install sends no poll hint.
function demoSlowed(ms: number): number {
  const poll = getDemoInfo().poll
  return poll ? Math.max(ms * poll.factor, poll.minMs) : ms
}

export function pollMs(tier: PollTier): number {
  return demoSlowed(resolveTierMs(tier))
}

/**
 * Poll cadence for a query the change stream covers; call it per render, not at import.
 * With a topic, only a stream that nudges this caller for that topic slows the poll.
 */
export function topicPollMs(tier: PollTier, topic?: string): number {
  const ms = resolveTierMs(tier)
  return demoSlowed(streamHealthy && tier !== 'live' ? liveMs(ms, topic) : ms)
}

/** The slow fallback for a poll of ms, when the stream is healthy and covers topic. */
export function liveMs(ms: number, topic?: string): number {
  if (!streamHealthy) return ms
  if (topic === undefined) return ms * resolveStreamFactor()
  if (!policy.liveTopics.has(topic)) return ms
  return Math.max(ms, policy.fallbackMs ?? ms * resolveStreamFactor())
}
