import { useEffect, useState } from 'react'

// False only while the attached element is scrolled out of view, so a card
// that has not rendered yet still loads its first data.
export function useOnScreen(): [(el: HTMLElement | null) => void, boolean] {
  const [el, setEl] = useState<HTMLElement | null>(null)
  const [onScreen, setOnScreen] = useState(true)

  useEffect(() => {
    if (!el || typeof IntersectionObserver === 'undefined') return undefined
    const io = new IntersectionObserver((entries) => {
      const last = entries.at(-1)
      if (last) setOnScreen(last.isIntersecting)
    })
    io.observe(el)
    return () => {
      io.disconnect()
      setOnScreen(true)
    }
  }, [el])

  return [setEl, onScreen]
}

// ref: bbf77247e5b0
