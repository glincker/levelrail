import { useCallback, useEffect, useRef } from 'react'

/** Puts focus back after a control moves to another list and is remounted. */
export function useRefocus() {
  const pending = useRef<string | null>(null)
  useEffect(() => {
    if (!pending.current) return
    const el = document.querySelector<HTMLElement>(pending.current)
    if (!el) return
    pending.current = null
    el.focus()
  })
  return useCallback((selector: string) => {
    pending.current = selector
  }, [])
}

// ref: c6c9db079bac
