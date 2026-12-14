import { useCallback, useState } from 'react'

const PARAM = 'zone'

function readStored(key: string): string {
  try {
    return window.localStorage.getItem(key) ?? ''
  } catch {
    return ''
  }
}

// Order: URL param, deep link focus, per tab memory, then the first zone.
export function useZoneSelection({
  tab,
  zoneIds,
  focusZone,
  allowAll = false,
  storageKey,
}: Readonly<{
  tab: string
  zoneIds: string[]
  focusZone?: string
  allowAll?: boolean
  storageKey?: string
}>): [string, (id: string) => void] {
  const key = storageKey ?? `levelrail.cloudflare.zone.${tab}`
  const [picked, setPicked] = useState<string | null>(() => {
    const url = new URLSearchParams(window.location.search).get(PARAM)
    return url ?? (focusZone || null)
  })

  const select = useCallback(
    (id: string) => {
      setPicked(id)
      const p = new URLSearchParams(window.location.search)
      if (id) p.set(PARAM, id)
      else p.delete(PARAM)
      const qs = p.toString()
      window.history.replaceState(
        window.history.state,
        '',
        `${window.location.pathname}${qs ? `?${qs}` : ''}${window.location.hash}`,
      )
      try {
        window.localStorage.setItem(key, id)
      } catch {
        // Storage can be blocked; the choice then lasts for this visit only.
      }
    },
    [key],
  )

  const valid = (id: string | null) =>
    id !== null && (id === '' ? allowAll : zoneIds.includes(id))
  const stored = readStored(key)
  const value = valid(picked)
    ? (picked as string)
    : valid(stored)
      ? stored
      : allowAll
        ? ''
        : (zoneIds[0] ?? '')
  return [value, select]
}

// ref: 91d0b3e8a5c4

// ref: 208a8948c06c
