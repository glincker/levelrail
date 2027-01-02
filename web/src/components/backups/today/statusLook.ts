import type { ResourceStatus } from './todayModel'

export const STATUS_VARIANT: Record<
  ResourceStatus,
  'success' | 'info' | 'warning' | 'destructive' | 'muted'
> = {
  failing: 'destructive',
  unprotected: 'destructive',
  noBackup: 'warning',
  untested: 'warning',
  stale: 'warning',
  localOnly: 'info',
  proven: 'success',
}

// ref: e86da32bb13d
