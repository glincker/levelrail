import { useEffect, useState } from 'react'

// A plain decrementing counter: reading Date.now() during render is impure.
export function useRetryCountdown() {
  const [secondsRemaining, setSecondsRemaining] = useState(0)
  // Announced once: a ticking live region would interrupt a screen reader every second.
  const [lockSeconds, setLockSeconds] = useState(0)
  const isRateLimited = secondsRemaining > 0

  useEffect(() => {
    if (!isRateLimited) {
      return
    }
    const id = window.setInterval(() => {
      setSecondsRemaining((s) => Math.max(0, s - 1))
    }, 1000)
    return () => {
      window.clearInterval(id)
    }
  }, [isRateLimited])

  function start(seconds: number) {
    setSecondsRemaining(seconds)
    setLockSeconds(seconds)
  }

  return { secondsRemaining, lockSeconds, isRateLimited, start }
}

// Lockouts run to many minutes, so raw seconds are unreadable.
export function formatWait(totalSeconds: number): string {
  if (totalSeconds < 60) return `${totalSeconds}s`
  const minutes = Math.floor(totalSeconds / 60)
  const seconds = totalSeconds % 60
  return seconds === 0 ? `${minutes} min` : `${minutes} min ${seconds}s`
}

// ref: eca715198cb5
