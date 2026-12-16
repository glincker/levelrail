import { Badge } from '@/components/ui/badge'

const GOOD = new Set(['running', 'available', 'active', 'public'])
const BAD = new Set(['terminated', 'shutting-down', 'failed'])
const BUSY = new Set(['pending', 'stopping', 'rebooting'])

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

// ref: bd1a1adf42e1
