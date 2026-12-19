import { useEffect, useSyncExternalStore } from 'react'
import { useIsDemo } from '@/hooks/useDemo'
import { useAuthUsername } from '../hooks/useAuthUsername'
import { useIsRoot } from '../hooks/useIsRoot'
import { useSetupGuide } from '../queries/setupGuide'
import type { SetupGuide } from './setupGuide'
import { showGuideEntryPoints } from './setupGuide'

// Hiding the bubble is a local, per-user choice; the server-side guide stays visible on its page.
const PREFIX = 'get-started-bubble:hidden:'
const listeners = new Set<() => void>()
const memory = new Map<string, boolean>()
let rev = 0

function key(user: string | null): string {
  return PREFIX + (user ?? '')
}

export function isBubbleHidden(user: string | null): boolean {
  const k = key(user)
  const cached = memory.get(k)
  if (cached !== undefined) return cached
  try {
    return localStorage.getItem(k) === '1'
  } catch {
    return false
  }
}

export function setBubbleHidden(user: string | null, hidden: boolean): void {
  const k = key(user)
  memory.set(k, hidden)
  try {
    if (hidden) localStorage.setItem(k, '1')
    else localStorage.removeItem(k)
  } catch {
    // The in-memory copy still applies for this tab.
  }
  rev += 1
  listeners.forEach((l) => {
    l()
  })
}

// One floating card at a time: the Canvas offer or the Get started page itself replaces the bubble.
let suppressCount = 0

/** useSuppressBubble hides the bubble while the caller is mounted with active true. */
export function useSuppressBubble(active: boolean): void {
  useEffect(() => {
    if (!active) return
    suppressCount += 1
    rev += 1
    listeners.forEach((l) => {
      l()
    })
    return () => {
      suppressCount -= 1
      rev += 1
      listeners.forEach((l) => {
        l()
      })
    }
  }, [active])
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => listeners.delete(l)
}

/** useBubbleHidden returns the signed-in user's choice plus a setter bound to that user. */
export function useBubbleHidden(): [boolean, (hidden: boolean) => void] {
  const user = useAuthUsername()
  useSyncExternalStore(
    subscribe,
    () => rev,
    () => 0,
  )
  return [
    isBubbleHidden(user),
    (hidden: boolean) => {
      setBubbleHidden(user, hidden)
    },
  ]
}

/** useGuideBubble is shared by the bubble and the menu item that brings it back. */
export function useGuideBubble(): {
  guide: SetupGuide | undefined
  eligible: boolean
  suppressed: boolean
  hidden: boolean
  setHidden: (hidden: boolean) => void
} {
  const isRoot = useIsRoot()
  const isDemo = useIsDemo()
  const { data: guide } = useSetupGuide()
  const [hidden, setHidden] = useBubbleHidden()
  const eligible = !isDemo && isRoot && showGuideEntryPoints(guide)
  return { guide, eligible, suppressed: suppressCount > 0, hidden, setHidden }
}

/** useCanShowGuideBubble is true while the bubble is hidden but setup is still unfinished. */
export function useCanShowGuideBubble(): { can: boolean; show: () => void } {
  const { eligible, hidden, setHidden } = useGuideBubble()
  return {
    can: eligible && hidden,
    show: () => {
      setHidden(false)
    },
  }
}

// ref: 23cd663e103b
