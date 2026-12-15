import { Badge } from '@/components/ui/badge'

const GOOD = new Set(['running', 'available', 'active', 'attached'])
const BUSY = new Set([
  'initializing',
  'starting',
  'stopping',
  'migrating',
  'rebuilding',
  'deleting',
  'creating',
])

// Hetzner statuses are provider text, shown as is.
export function StatusChip({ status }: Readonly<{ status: string }>) {
  const variant = GOOD.has(status)
    ? 'success'
    : BUSY.has(status)
      ? 'warning'
      : 'muted'
  return <Badge variant={variant}>{status || '-'}</Badge>
}

// ref: 088d0aadb16d
