import { useCallback, useLayoutEffect, useRef, useState } from 'react'

/**
 * Picks which tabs fit the host width. The measure row holds one child per tab
 * plus a last child for the "More" trigger; the active tab is always kept.
 * Returns null while everything fits (or nothing is measurable, e.g. jsdom).
 */
export function useOverflowTabs(signature: string, activeIndex: number) {
  const hostRef = useRef<HTMLDivElement>(null)
  const measureRef = useRef<HTMLDivElement>(null)
  const [visible, setVisible] = useState<ReadonlySet<number> | null>(null)

  const compute = useCallback(() => {
    const host = hostRef.current
    const measure = measureRef.current
    if (!host || !measure) return
    const avail = host.clientWidth
    const kids = Array.from(measure.children) as HTMLElement[]
    const moreEl = kids.pop()
    const widths = kids.map((k) => k.offsetWidth)
    if (avail === 0 || !moreEl || widths.every((w) => w === 0)) {
      setVisible(null)
      return
    }
    const gap = parseFloat(getComputedStyle(measure).columnGap) || 0
    const total = widths.reduce((a, w) => a + w, 0) + gap * (widths.length - 1)
    if (total <= avail) {
      setVisible(null)
      return
    }
    let room = avail - moreEl.offsetWidth - gap
    const keep = new Set<number>()
    if (activeIndex >= 0 && widths[activeIndex] !== undefined) {
      keep.add(activeIndex)
      room -= (widths[activeIndex] ?? 0) + gap
    }
    for (let i = 0; i < widths.length; i++) {
      if (keep.has(i)) continue
      const w = (widths[i] ?? 0) + gap
      if (w > room) break
      keep.add(i)
      room -= w
    }
    setVisible((prev) =>
      prev && prev.size === keep.size && [...keep].every((i) => prev.has(i))
        ? prev
        : keep,
    )
  }, [activeIndex])

  useLayoutEffect(() => {
    compute()
    const host = hostRef.current
    if (!host || typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(compute)
    ro.observe(host)
    // Web fonts change tab widths after first paint.
    void document.fonts?.ready.then(compute)
    return () => {
      ro.disconnect()
    }
  }, [compute, signature])

  return { hostRef, measureRef, visible }
}

// ref: 4d7296ca489e
