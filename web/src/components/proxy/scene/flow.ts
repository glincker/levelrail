// How each cable behaves: speed, spacing and colour of its packets. They show
// the state of a route, not a measured request rate.
import type { RouteHealth } from '../proxyModel'
import type { Vec3 } from './math'

export interface SceneState {
  health: RouteHealth[]
  proxyHealth: RouteHealth
  /** Index of the traced destination, or -1. */
  active: number
  tracing: boolean
  /** No destinations yet: stand-ins are drawn and nothing flows. */
  waiting: boolean
  /** Index of the destination under the pointer or focus, or -1. */
  hover: number
}

export interface LinkFlow {
  speed: number
  spacing: number
  /** Brightness of the trail behind each packet; 0 draws no trail. */
  trail: number
  idle: number
  /** Share of the cable a packet covers before it is lost. */
  reach: number
  tone: Vec3
}

export const TONE: Record<RouteHealth, Vec3> = {
  ok: [0.02, 0.85, 0.38],
  problem: [1, 0.07, 0.06],
  unknown: [0.34, 0.38, 0.45],
}
export const ACCENT: Vec3 = [0.03, 0.55, 0.95]

const BY_HEALTH: Record<RouteHealth, Omit<LinkFlow, 'tone'>> = {
  ok: { speed: 1.35, spacing: 1.75, trail: 1.5, idle: 0.14, reach: 1 },
  unknown: { speed: 0.55, spacing: 2.6, trail: 0.45, idle: 0.07, reach: 1 },
  problem: { speed: 0.9, spacing: 2.4, trail: 0, idle: 0.42, reach: 0.5 },
}

const QUIET: LinkFlow = {
  speed: 0,
  spacing: 2,
  trail: 0,
  idle: 0.05,
  reach: 0,
  tone: TONE.unknown,
}

export function outboundFlow(state: SceneState, i: number): LinkFlow {
  if (state.waiting) return QUIET
  const health = state.health[i] ?? 'unknown'
  const base = { ...BY_HEALTH[health], tone: TONE[health] }
  if (!state.tracing || state.active !== i) return base
  return {
    ...base,
    speed: 2.6,
    spacing: 1.3,
    idle: 0.45,
    trail: health === 'problem' ? 0 : 2.2,
    tone: health === 'problem' ? TONE.problem : ACCENT,
  }
}

export function inboundFlow(state: SceneState): LinkFlow {
  const base = { ...BY_HEALTH[state.proxyHealth], tone: ACCENT }
  if (state.proxyHealth === 'unknown') return { ...base, tone: TONE.unknown }
  return state.tracing ? { ...base, speed: 2.6, spacing: 1.3, trail: 2 } : base
}

/** 1 keeps a destination in focus, lower steps it back, 0 is a stand-in. */
export function focusOf(state: SceneState, i: number) {
  if (state.waiting) return 0
  const lead =
    state.hover >= 0 ? state.hover : state.tracing ? state.active : -1
  return lead < 0 || lead === i ? 1 : 0.32
}

// ref: 0a0d0e8cbf8b
