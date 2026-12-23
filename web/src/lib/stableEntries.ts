import { useState } from 'react'

function sameValue(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true
  if (typeof a !== 'object' || typeof b !== 'object' || !a || !b) return false
  if (Array.isArray(a) !== Array.isArray(b)) return false
  if (Array.isArray(a) && Array.isArray(b)) {
    return a.length === b.length && a.every((v, i) => sameValue(v, b[i]))
  }
  const ka = Object.keys(a)
  const kb = Object.keys(b)
  if (ka.length !== kb.length) return false
  return ka.every((k) =>
    sameValue(
      (a as Record<string, unknown>)[k],
      (b as Record<string, unknown>)[k],
    ),
  )
}

// Keeps the previous object for every entry whose data did not change, so memoised cards skip a render.
export function reuseRecord<T>(
  prev: Readonly<Record<string, T>>,
  next: Record<string, T>,
): Record<string, T> {
  const keys = Object.keys(next)
  let same = keys.length === Object.keys(prev).length
  const out: Record<string, T> = {}
  for (const k of keys) {
    const old = prev[k]
    if (old !== undefined && sameValue(old, next[k])) out[k] = old
    else {
      out[k] = next[k] as T
      same = false
    }
  }
  return same ? prev : out
}

export function reuseMap<T>(
  prev: ReadonlyMap<string, T>,
  next: ReadonlyMap<string, T>,
): ReadonlyMap<string, T> {
  let same = prev.size === next.size
  const out = new Map<string, T>()
  for (const [k, v] of next) {
    const old = prev.get(k)
    if (old !== undefined && sameValue(old, v)) out.set(k, old)
    else {
      out.set(k, v)
      same = false
    }
  }
  return same ? prev : out
}

// Keeps the last result in state (adjusting state while rendering is the sanctioned way to carry it).
function useReused<V>(next: V, reuse: (prev: V, next: V) => V): V {
  const [kept, setKept] = useState(next)
  const out = reuse(kept, next)
  if (out !== kept) setKept(out)
  return out
}

export function useReusedMap<T>(
  next: ReadonlyMap<string, T>,
): ReadonlyMap<string, T> {
  return useReused(next, reuseMap)
}

export function useReusedRecord<T>(next: Record<string, T>): Record<string, T> {
  return useReused(next, reuseRecord)
}

// ref: 2f0a20c87a1a
