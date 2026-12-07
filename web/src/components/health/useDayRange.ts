import { useMemo } from 'react'
import { useMinuteNow } from '../../hooks/useMinuteNow'
import type { MetricRangeParams } from '../../queries/metrics'

export const DAY_MS = 24 * 60 * 60 * 1000
const MINUTE_MS = 60_000

/** The last 24 hours, moving once a minute so the verdict and charts share queries. */
export function useDayRange(): MetricRangeParams {
  const now = useMinuteNow()
  const to = Math.floor(now / MINUTE_MS) * MINUTE_MS
  return useMemo(
    () => ({ from: new Date(to - DAY_MS), to: new Date(to) }),
    [to],
  )
}

// ref: aa2d74838071
