import { useCallback, useEffect, useState } from 'react'
import { isDialogOpen, isTypingTarget } from '../lib/shortcuts'

const KEY = 'levelrail-canvas-fullscreen'

function read(): boolean {
  try {
    return window.sessionStorage.getItem(KEY) === '1'
  } catch {
    return false
  }
}

// Per tab session on purpose: a new tab starts with the normal shell again.
export function useCanvasFullscreen(): [boolean, (on: boolean) => void] {
  const [on, setOn] = useState(read)
  const set = useCallback((next: boolean) => {
    setOn(next)
    try {
      if (next) window.sessionStorage.setItem(KEY, '1')
      else window.sessionStorage.removeItem(KEY)
    } catch {
      // Storage can be blocked; the mode still applies for this page.
    }
  }, [])

  useEffect(() => {
    if (!on) return
    // The canvas marks Escape handled when it only closed a panel.
    function onKey(e: KeyboardEvent) {
      if (e.key !== 'Escape' || e.defaultPrevented) return
      if (isTypingTarget(e.target) || isDialogOpen()) return
      set(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [on, set])

  return [on, set]
}

// ref: 870a484afe91
