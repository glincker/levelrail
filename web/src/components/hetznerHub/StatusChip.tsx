import { Badge } from '@/components/ui/badge'

const GOOD = new Set([
  'running',
  'available',
  'active',
  'attached',
  'online',
  'succeeded',
])
const BAD = new Set(['errored', 'error', 'failed', 'degraded'])
const BUSY = new Set([
  'initializing',
  'starting',
  'stopping',
  'migrating',
  'rebuilding',
  'deleting',
  'creating',
  'new',
  'provisioning',
  'waiting',
  'upgrading',
  'deprovisioning',
])

// Provider statuses are provider text, shown as is.
export function StatusChip({ status }: Readonly<{ status: string }>) {
  const variant = GOOD.has(status)
    ? 'success'
    : BAD.has(status)
      ? 'destructive'
      : BUSY.has(status)
        ? 'warning'
        : 'muted'
  return <Badge variant={variant}>{status || '-'}</Badge>
}

// ref: 088d0aadb16d
