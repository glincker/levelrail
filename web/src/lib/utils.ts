import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

// API values can arrive in another shape than declared, and an object rendered as a child crashes React.
export function asCount(v: unknown): number {
  const n = v && typeof v === 'object' && 'total' in v ? v.total : v
  return typeof n === 'number' && Number.isFinite(n) && n > 0 ? n : 0
}

// Go encodes a nil slice as null.
export function asList<T>(v: readonly T[] | null | undefined): T[] {
  return Array.isArray(v) ? (v as T[]).slice() : []
}

/** Coerces router search values (the router JSON-parses numbers) to strings. */
export function stringifySearch(
  search: Record<string, unknown>,
): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(search).slice(0, 40)) {
    if (typeof v === 'string') out[k] = v
    else if (typeof v === 'number' || typeof v === 'boolean') out[k] = String(v)
  }
  return out
}
