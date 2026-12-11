import { useCallback, useMemo } from 'react'
import {
  NAV_PINS_STORAGE_KEY,
  maxNavPins,
  parsePins,
  readPins,
  togglePin,
} from '@/lib/navPins'
import { useStoredRaw, writeRaw } from '@/lib/usage/localStore'

export function useNavPins() {
  const raw = useStoredRaw(NAV_PINS_STORAGE_KEY)
  const pins = useMemo(() => parsePins(raw), [raw])
  const max = maxNavPins()
  const toggle = useCallback((id: string) => {
    writeRaw(NAV_PINS_STORAGE_KEY, JSON.stringify(togglePin(readPins(), id)))
  }, [])
  return { pins, toggle, full: pins.length >= max, max }
}
