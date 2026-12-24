import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { cn } from '@/lib/utils'

const STACK = 'flex min-w-0 flex-col gap-4'
// Room the top bar and the gaps take from the window.
const CHROME_PX = 120

const PIN_TOP =
  '@min-[58rem]/page:sticky @min-[58rem]/page:top-(--glinr-aside-top)'
const PIN_BOTTOM =
  '@min-[58rem]/page:sticky @min-[58rem]/page:bottom-4 @min-[58rem]/page:self-end'

/** Whether the rail fits in the window, so it can stay pinned to the top. */
function useFitsWindow() {
  const ref = useRef<HTMLElement>(null)
  const [fits, setFits] = useState(true)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => {
      setFits(el.offsetHeight <= window.innerHeight - CHROME_PX)
    }
    measure()
    window.addEventListener('resize', measure)
    const observer =
      typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure)
    observer?.observe(el)
    return () => {
      window.removeEventListener('resize', measure)
      observer?.disconnect()
    }
  }, [])
  return { ref, fits }
}

/**
 * Two columns, about 65/35, with a sticky rail; one column on narrow pages.
 * Needs a PageTemplate (or any `@container/page`) around it.
 */
export function RailLayout({
  children,
  rail,
  railLabel,
  className,
}: {
  children: ReactNode
  rail: ReactNode
  /** Accessible name of the rail landmark. */
  railLabel: string
  className?: string
}) {
  const { ref, fits } = useFitsWindow()
  return (
    <div
      className={cn(
        'grid grid-cols-1 items-start gap-4 @min-[58rem]/page:grid-cols-[minmax(0,1.85fr)_minmax(0,1fr)]',
        className,
      )}
    >
      <div className={STACK}>{children}</div>
      {/* A rail taller than the window pins to its bottom, so nothing in it is unreachable. */}
      <aside
        ref={ref}
        aria-label={railLabel}
        className={cn(STACK, fits ? PIN_TOP : PIN_BOTTOM)}
      >
        {rail}
      </aside>
    </div>
  )
}
