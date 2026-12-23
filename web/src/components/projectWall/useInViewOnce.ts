import { useEffect, useRef, useState } from 'react'

// Latches true on first intersection so a card fetches once and keeps its data on scroll.
export function useInViewOnce<T extends Element>() {
  const ref = useRef<T | null>(null)
  const [seen, setSeen] = useState(false)
  const supported = typeof IntersectionObserver !== 'undefined'
  useEffect(() => {
    const el = ref.current
    if (seen || !el) return
    if (!supported) return
    const io = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) {
        setSeen(true)
        io.disconnect()
      }
    })
    io.observe(el)
    return () => io.disconnect()
  }, [seen, supported])
  return { ref, seen: seen || !supported }
}

// ref: 94003578bbcd
