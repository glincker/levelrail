import { useEffect, useRef, useState, type ReactNode } from 'react'
import { cn } from '@/lib/utils'
import './signInDecision.css'

const HOLD_MS = 1600
const EXIT_MS = 340

export function DecisionMark({ approved }: { approved: boolean }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2.5"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={cn(
        'signin-mark size-6 shrink-0 motion-safe:animate-in motion-safe:zoom-in-50',
        approved ? 'text-tone-success' : 'text-tone-danger',
      )}
    >
      <circle cx="12" cy="12" r="10" className="opacity-30" />
      <path
        pathLength="1"
        d={approved ? 'M7.5 12.5l3 3 6-6.5' : 'M8.5 8.5l7 7M15.5 8.5l-7 7'}
      />
    </svg>
  )
}

// Holds the confirmation, then collapses the row before the list drops it.
export function DecisionExit({
  decided,
  onDone,
  className,
  children,
}: {
  decided: boolean
  onDone: () => void
  className?: string
  children: ReactNode
}) {
  const [leaving, setLeaving] = useState(false)
  const done = useRef(onDone)
  useEffect(() => {
    done.current = onDone
  })
  useEffect(() => {
    if (!decided) return
    const hold = setTimeout(() => {
      setLeaving(true)
    }, HOLD_MS)
    const exit = setTimeout(() => {
      done.current()
    }, HOLD_MS + EXIT_MS)
    return () => {
      clearTimeout(hold)
      clearTimeout(exit)
    }
  }, [decided])
  return (
    <div className="signin-exit" data-leaving={leaving ? '' : undefined}>
      <div className={className}>{children}</div>
    </div>
  )
}

// ref: adcf2609441a
