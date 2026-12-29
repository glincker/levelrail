import { useEffect, useState } from 'react'

// False only while the attached element is scrolled out of view, so a card
// that has not rendered yet still loads its first data. Lists of rows pass
// initial=false so off screen rows never send that first request.
export function useOnScreen(
  initial = true,
): [(el: HTMLElement | null) => void, boolean] {
  const [el, setEl] = useState<HTMLElement | null>(null)
  const [onScreen, setOnScreen] = useState(initial)

  useEffect(() => {
    if (!el || typeof IntersectionObserver === 'undefined') return undefined
    const io = new IntersectionObserver((entries) => {
      const last = entries.at(-1)
      if (last) setOnScreen(last.isIntersecting)
    })
    io.observe(el)
    return () => {
      io.disconnect()
      setOnScreen(initial)
    }
  }, [el, initial])

  return [setEl, typeof IntersectionObserver === 'undefined' || onScreen]
}

// ref: bbf77247e5b0
