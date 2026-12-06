import { focusManager } from '@tanstack/react-query'

const CHECK_MS = 15_000
const INPUT_EVENTS = [
  'pointerdown',
  'pointermove',
  'keydown',
  'wheel',
  'touchstart',
] as const

/**
 * Interval for a query that must keep polling while the tab is idle (emergency lock):
 * pair it with refetchIntervalInBackground, and a hidden tab still stays quiet.
 */
export function visibleInterval(ms: number): () => number | false {
  return () => (document.visibilityState === 'hidden' ? false : ms)
}

interface IdleDeps {
  now?: () => number
  setFocused?: (focused: boolean | undefined) => void
}

/**
 * Stops interval polling after idleMs() without input and resumes on the next input.
 * The change stream stays open, so covered lists still update while paused.
 */
export function startIdlePause(
  idleMs: () => number,
  deps: IdleDeps = {},
): () => void {
  const now = deps.now ?? Date.now
  const setFocused = deps.setFocused ?? ((f) => focusManager.setFocused(f))
  let last = now()
  let paused = false

  const resume = () => {
    last = now()
    if (!paused) return
    paused = false
    // Undefined hands focus back to page visibility, and a stale list refetches on the way.
    setFocused(undefined)
  }
  const check = () => {
    const limit = idleMs()
    if (limit > 0 && !paused && now() - last >= limit) {
      paused = true
      setFocused(false)
    } else if (limit <= 0 && paused) {
      resume()
    }
  }

  for (const ev of INPUT_EVENTS) {
    window.addEventListener(ev, resume, { passive: true })
  }
  const timer = setInterval(check, CHECK_MS)
  return () => {
    for (const ev of INPUT_EVENTS) window.removeEventListener(ev, resume)
    clearInterval(timer)
    if (paused) setFocused(undefined)
  }
}

// ref: 905b1f46a6dc
