// The one place that gathers verdict inputs, so header badge and page agree.
import { useQuery } from '@tanstack/react-query'
import { healthVerdict, type HealthVerdict } from '../../lib/healthVerdict'
import { restartTimestamps } from '../../lib/restartSamples'
import { appSleepQueryOptions } from '../../queries/appSleep'
import { appStatusQueryOptions } from '../../queries/appStatus'
import { useAppTimeline } from '../../queries/appTimeline'
import { useDeployStatus } from '../../queries/deploys'
import { useMetricSeries } from '../../queries/metrics'
import { useDayRange } from './useDayRange'
import { useAppHealthExplain } from '../../queries/healthExplain'
import { useAppHealthScore } from '../../queries/healthScore'

export function useHealthVerdict(name: string, enabled = true) {
  const { data: deployConditions } = useDeployStatus(name)
  const explain = useAppHealthExplain(name, enabled)
  const score = useAppHealthScore(name, enabled)
  const status = useQuery({ ...appStatusQueryOptions(name), enabled })
  const sleep = useQuery({
    ...appSleepQueryOptions(name),
    staleTime: 15_000,
    retry: false,
  })
  const timeline = useAppTimeline(name, enabled)
  const restarts = useMetricSeries(
    name,
    'container_restart_count',
    useDayRange(),
    { enabled },
  )
  const restartTimes = restarts.data && restartTimestamps(restarts.data.points)
  const live = status.data?.conditions
  const verdict: HealthVerdict = healthVerdict({
    conditions: live && live.length > 0 ? live : deployConditions,
    asleep: sleep.data?.sleeping ?? false,
    asleepSince: sleep.data?.since,
    explain: explain.data,
    score: score.data,
    status: status.data,
    timeline: timeline.data,
    restartTimes,
  })
  return {
    verdict,
    loading: enabled && (explain.isLoading || score.isLoading),
    explain: explain.data,
    score: score.data,
    status: status.data,
    conditions: live && live.length > 0 ? live : deployConditions,
    sleep: sleep.data,
    restartTimes,
  }
}

// ref: bf5f60594055
