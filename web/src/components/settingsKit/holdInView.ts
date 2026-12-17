const HOLD_MS = 3000
const STOP_EVENTS = ['wheel', 'touchstart', 'keydown', 'pointerdown'] as const

/** Keeps el aligned to the top while content above it loads; stops on any user input or after 3 s. */
export function holdInView(el: Element): () => void {
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  const align = () => {
    el.scrollIntoView({ block: 'start', behavior: 'auto' })
  }
  el.scrollIntoView({ block: 'start', behavior: reduced ? 'auto' : 'smooth' })
  const observer = new ResizeObserver(align)
  observer.observe(document.body)
  let timer = 0
  const stop = () => {
    observer.disconnect()
    window.clearTimeout(timer)
    for (const type of STOP_EVENTS) window.removeEventListener(type, stop)
  }
  timer = window.setTimeout(stop, HOLD_MS)
  for (const type of STOP_EVENTS) {
    window.addEventListener(type, stop, { passive: true })
  }
  return stop
}

// ref: a38429ed7936
