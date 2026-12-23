import { useSyncExternalStore } from 'react'
import { prefersReducedMotion } from '../lib/reducedMotion'

const QUERY = '(prefers-reduced-motion: reduce)'

// Listens to both the OS query and the app data-motion override on <html>.
function subscribe(cb: () => void) {
  const mq =
    typeof window.matchMedia === 'function' ? window.matchMedia(QUERY) : null
  mq?.addEventListener('change', cb)
  const observer = new MutationObserver(cb)
  observer.observe(document.documentElement, {
    attributes: true,
    attributeFilter: ['data-motion'],
  })
  return () => {
    mq?.removeEventListener('change', cb)
    observer.disconnect()
  }
}

export function usePrefersReducedMotion(): boolean {
  return useSyncExternalStore(subscribe, prefersReducedMotion, () => false)
}
