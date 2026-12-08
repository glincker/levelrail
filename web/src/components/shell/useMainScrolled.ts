import { useEffect, useState } from 'react'

export const MAIN_SENTINEL_ATTR = 'data-main-sentinel'

// A sentinel at the top of the page leaves the viewport once anything scrolls
// under the sticky header, so no scroll listener runs on the main thread.
export function useMainScrolled(): boolean {
  const [scrolled, setScrolled] = useState(false)
  useEffect(() => {
    const sentinel = document.querySelector(`[${MAIN_SENTINEL_ATTR}]`)
    if (!sentinel || typeof IntersectionObserver === 'undefined') return
    const observer = new IntersectionObserver(
      (entries) => {
        const last = entries[entries.length - 1]
        if (last) setScrolled(!last.isIntersecting)
      },
      { threshold: 0 },
    )
    observer.observe(sentinel)
    return () => observer.disconnect()
  }, [])
  return scrolled
}
