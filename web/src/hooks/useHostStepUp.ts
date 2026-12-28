import { useCallback, useState } from 'react'
import { isStepUpRequired } from '../queries/envProtection'

interface Waiting {
  verified: () => void
  cancel: () => void
}

// Runs a server change and, when the server wants proof of identity, waits
// for the confirm dialog and runs it once more.
export function useHostStepUp() {
  const [waiting, setWaiting] = useState<Waiting | null>(null)

  const run = useCallback(async <T>(change: () => Promise<T>): Promise<T> => {
    try {
      return await change()
    } catch (error) {
      if (!isStepUpRequired(error)) throw error
      const verified = await new Promise<boolean>((resolve) => {
        setWaiting({
          verified: () => resolve(true),
          cancel: () => resolve(false),
        })
      })
      setWaiting(null)
      if (!verified) throw error
      return change()
    }
  }, [])

  return { run, waiting }
}

// ref: f321ed0908a0
