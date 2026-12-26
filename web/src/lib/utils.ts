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
