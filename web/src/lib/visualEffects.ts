// How much the signed-out and first run screens move, kept in this browser because it applies before any account.
import { useSyncExternalStore } from 'react'
import { usePrefersReducedMotion } from '../hooks/usePrefersReducedMotion'
import { prefersReducedMotion } from './reducedMotion'

export const VISUAL_EFFECTS = ['full', 'calm', 'simple'] as const
export type VisualEffects = (typeof VISUAL_EFFECTS)[number]

const KEY = 'levelrail.effects'
const DEFAULT_MIN_CORES = 4
const MIN_CORES =
  Number(import.meta.env.VITE_ONBOARDING_MOTION_MIN_CORES) || DEFAULT_MIN_CORES

const listeners = new Set<() => void>()
// Covers a browser that blocks storage: the choice then lasts for the page.
let chosen: VisualEffects | undefined

function stored(): VisualEffects | undefined {
  try {
    const raw = window.localStorage.getItem(KEY)
    return VISUAL_EFFECTS.find((e) => e === raw)
  } catch {
    return undefined
  }
}

/** Someone who saves data, or has a small device, starts calm. */
function isLowPower(): boolean {
  const { connection } = navigator as Navigator & {
    connection?: { saveData?: boolean }
  }
  return (
    connection?.saveData === true || navigator.hardwareConcurrency < MIN_CORES
  )
}

/** visualEffects is what applies now. Reduced motion wins over a chosen "full", never over "simple". */
export function visualEffects(): VisualEffects {
  const pick = chosen ?? stored() ?? (isLowPower() ? 'calm' : 'full')
  return pick === 'full' && prefersReducedMotion() ? 'calm' : pick
}

export function setVisualEffects(next: VisualEffects): void {
  chosen = next
  try {
    window.localStorage.setItem(KEY, next)
  } catch {
    // Kept in memory above.
  }
  listeners.forEach((l) => l())
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function useVisualEffects(): VisualEffects {
  // Renders again when the motion setting changes; the store reads it itself.
  usePrefersReducedMotion()
  return useSyncExternalStore(subscribe, visualEffects)
}

// ref: fe5b107776b3
