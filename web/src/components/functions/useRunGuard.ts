import { useEffect } from 'react'
import { useBlocker } from '@tanstack/react-router'

// An ended session must still reach sign in.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

/** Holds the page while writes run, so a half finished run is not lost from view. */
export function useRunGuard(busy: boolean) {
  useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: !busy,
    enableBeforeUnload: false,
  })
  useEffect(() => {
    if (!busy) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [busy])
}

// ref: a271bb621659
