import { useQuery } from '@tanstack/react-query'
import { browserTimezone } from '@/lib/userPreferences'
import { isUntouchedZone } from '@/lib/zoneTime'
import { policyQueryOptions } from '@/queries/upgradeSchedule'

// The zone new schedules start in: the update window's, or the browser's until one is chosen.
export function useInstanceZone(enabled: boolean): string {
  const policy = useQuery({ ...policyQueryOptions(), enabled }).data
  const chosen =
    policy && !isUntouchedZone(policy)
      ? policy.timezone || policy.server_timezone
      : ''
  return chosen || browserTimezone()
}

// ref: 002ead44d938
