import { useQuery } from '@tanstack/react-query'
import { deployAttemptsQueryOptions } from '../queries/deployAttempts'
import { useAppStatus } from '../queries/appStatus'
import { useAppAsleep } from '../queries/appSleep'
import { useAppHealthExplain } from '../queries/healthExplain'
import { summarizeAppStatus } from '../lib/appStatus'
import { rollbackOffer, type RollbackOffer } from '../lib/rollbackOffer'
import { useCanDeploy } from './useCanDeploy'

/** The one-tap rollback offer for an app, or null when none is safe or allowed. */
export function useRollbackOffer(appName: string): RollbackOffer | null {
  const healthQuery = useAppHealthExplain(appName)
  const health = healthQuery.data
  const { data: status } = useAppStatus(appName)
  const { data: deploys } = useQuery(deployAttemptsQueryOptions(appName))
  const sleeping = useAppAsleep(appName)
  const canDeploy = useCanDeploy()
  // The poll time stands in for now, so render stays pure and re-checks each poll.
  const now = healthQuery.dataUpdatedAt
  if (!canDeploy || !Array.isArray(deploys)) return null
  const stopped =
    summarizeAppStatus(status?.conditions ?? []).label === 'Stopped'
  return rollbackOffer({ stopped, sleeping }, deploys, health?.state, now)
}

// ref: c815ba13f25b
