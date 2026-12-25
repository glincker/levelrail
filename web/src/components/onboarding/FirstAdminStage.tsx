import { useEffect, useRef, useState, type ReactNode } from 'react'
import { isWelcomeSeen, markWelcomeSeen } from '../../lib/onboardingRun'
import { LoginAttribution } from '../LoginAttribution'
import { FloatingStage } from './FloatingStage'
import { WelcomeScene } from './WelcomeScene'

/** FirstAdminStage holds the form of the very first account. Loaded only while a server has no admin. */
export default function FirstAdminStage({ children }: { children: ReactNode }) {
  const [seen, setSeen] = useState(isWelcomeSeen)
  const [started, setStarted] = useState(false)
  const form = useRef<HTMLDivElement>(null)
  // The button that had focus is gone, so the first empty field takes it.
  useEffect(() => {
    if (!started) return
    const fields = form.current?.querySelectorAll<HTMLInputElement>(
      'input:not([type=hidden], [readonly], [disabled])',
    )
    Array.from(fields ?? [])
      .find((f) => f.value === '')
      ?.focus()
  }, [started])
  const start = () => {
    markWelcomeSeen()
    setSeen(true)
    setStarted(true)
  }
  return (
    <FloatingStage
      art="account"
      footer={<LoginAttribution />}
      intro={seen ? null : <WelcomeScene onStart={start} />}
    >
      <div ref={form} className="flex min-h-0 flex-1 overflow-y-auto">
        <div className="m-auto flex w-full max-w-lg flex-col gap-4 px-5 py-6 sm:px-8">
          {children}
        </div>
      </div>
    </FloatingStage>
  )
}

// ref: 4a0d905532c6
