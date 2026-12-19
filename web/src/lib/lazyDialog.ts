import { useEffect, useState } from 'react'

// Mount a lazy dialog on first open and keep it, so close animations and focus return still run.
export function useMountedOnce(open: boolean): boolean {
  const [mounted, setMounted] = useState(open)
  if (open && !mounted) setMounted(true)
  return mounted
}

// Warm a dialog chunk once the page has painted, so the first click opens with no wait.
export function useIdlePreload(preload: () => void): void {
  useEffect(() => {
    const w = window as Window & {
      requestIdleCallback?: (cb: () => void) => number
      cancelIdleCallback?: (id: number) => void
    }
    if (w.requestIdleCallback) {
      const id = w.requestIdleCallback(preload)
      return () => w.cancelIdleCallback?.(id)
    }
    const id = window.setTimeout(preload, 1500)
    return () => window.clearTimeout(id)
  }, [preload])
}

// ref: 0cf59a0977ef
