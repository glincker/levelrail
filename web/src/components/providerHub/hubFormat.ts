import type { BudgetState, HubServer } from '@/lib/providerHub'

export type ChipVariant = 'success' | 'warning' | 'destructive' | 'muted'

const ACTIVE = new Set(['running', 'active', 'ready', 'online'])
const BUSY = new Set(['creating', 'provisioning', 'starting', 'pending'])
const FAILED = new Set(['failed', 'errored', 'error'])

export function serverVariant(state: string): ChipVariant {
  if (state === 'unknown_outcome') return 'warning'
  if (ACTIVE.has(state)) return 'success'
  if (BUSY.has(state)) return 'warning'
  if (FAILED.has(state)) return 'destructive'
  return 'muted'
}

export function isActiveServer(s: HubServer): boolean {
  return !s.releasedAt && !FAILED.has(s.state) && s.state !== 'released'
}

export const BUDGET_BAR: Record<BudgetState, string> = {
  ok: '[&_[data-slot=progress-indicator]]:bg-tone-success-solid',
  warning: '[&_[data-slot=progress-indicator]]:bg-tone-warning-solid',
  blocked: '[&_[data-slot=progress-indicator]]:bg-tone-danger-solid',
}

export function capitalize(s: string): string {
  return s ? s.charAt(0).toUpperCase() + s.slice(1) : s
}

// ref: 5e4b4821250a
