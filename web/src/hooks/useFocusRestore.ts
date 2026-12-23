import { useEffect, useRef, useState } from 'react'

type Options = {
  // True for targets that belong to the closing surface; pointer presses elsewhere skip the restore.
  inside?: (target: Element) => boolean
  // Used when the saved element left the document, for example a toolbar that unmounted.
  fallback?: string
}

/** Returns focus to the element that had it before a surface opened, unless the user moved on. */
export function useFocusRestore(active: boolean, options: Options = {}) {
  // Read during the first render, before child effects can move focus.
  const [initial] = useState(() =>
    typeof document === 'undefined' ? null : document.activeElement,
  )
  const first = useRef(true)
  const opts = useRef(options)
  useEffect(() => {
    opts.current = options
  })
  useEffect(() => {
    if (!active) return
    const now = first.current ? initial : document.activeElement
    first.current = false
    const saved =
      now instanceof HTMLElement && now !== document.body ? now : null
    let away = false
    const onDown = (e: Event) => {
      const t = e.target
      const inside = opts.current.inside
      if (t instanceof Element && inside && !inside(t)) away = true
    }
    document.addEventListener('pointerdown', onDown, true)
    return () => {
      document.removeEventListener('pointerdown', onDown, true)
      if (away) return
      const cur = document.activeElement
      if (cur && cur !== document.body && cur.isConnected) return
      const target =
        saved?.isConnected === true
          ? saved
          : opts.current.fallback
            ? document.querySelector<HTMLElement>(opts.current.fallback)
            : null
      target?.focus({ preventScroll: true })
    }
  }, [active, initial])
}

// ref: f587e990355b
