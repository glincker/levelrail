import { Badge } from '@/components/ui/badge'

function variantFor(status: number) {
  if (status >= 500) return 'destructive'
  if (status >= 400) return 'warning'
  if (status >= 200 && status < 400) return 'success'
  return 'muted'
}

/** HTTP status as a coloured chip; the number itself carries the meaning. */
export function RequestStatusBadge({ status }: { status: number }) {
  return (
    <Badge variant={variantFor(status)} className="tabular-nums">
      {status}
    </Badge>
  )
}

// ref: 9c3f9ffa212c
