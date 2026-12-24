import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { deployAttemptsQueryOptions } from '../queries/deployAttempts'
import { useAppStatus } from '../queries/appStatus'
import { useAppAsleep } from '../queries/appSleep'
import { useAppHealthExplain } from '../queries/healthExplain'
import { summarizeAppStatus } from '../lib/appStatus'
import { pollMs } from '../lib/pollTier'
import { rollbackOffer, type RollbackOffer } from '../lib/rollbackOffer'
import { useAbilities } from './useAbilities'

// Data older than two poll intervals is not trusted to say the app is still red.
const FRESH_POLLS = 2

/** The one-tap rollback offer for an app, or null when none is safe or allowed. */
export function useRollbackOffer(appName: string): RollbackOffer | null {
  const healthQuery = useAppHealthExplain(appName)
  const { data: status } = useAppStatus(appName)
  const deploysQuery = useQuery({
    ...deployAttemptsQueryOptions(appName),
    refetchInterval: pollMs('steady'),
  })
  const sleeping = useAppAsleep(appName)
  const { can } = useAbilities()
  const tickMs = pollMs('steady')
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => {
      setNow(Date.now())
    }, tickMs)
    return () => {
      window.clearInterval(id)
    }
  }, [tickMs])

  const deploys = deploysQuery.data
  if (!can('deploy') || !Array.isArray(deploys)) return null
  if (healthQuery.isError || deploysQuery.isError) return null
  const maxAge = FRESH_POLLS * tickMs
  const oldest = Math.min(healthQuery.dataUpdatedAt, deploysQuery.dataUpdatedAt)
  if (now - oldest > maxAge) return null
  const stopped =
    summarizeAppStatus(status?.conditions ?? []).label === 'Stopped'
  return rollbackOffer(
    { stopped, sleeping },
    deploys,
    healthQuery.data?.state,
    Math.max(now, oldest),
  )
}

// ref: c815ba13f25b
