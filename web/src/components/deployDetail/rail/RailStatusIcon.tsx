import {
  BanGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleDashedGlassIcon,
  CircleMinusGlassIcon,
  LoaderCircleGlassIcon,
  TriangleAlertGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type { RailStatus } from '../../../lib/deployRail'
import { SpinIcon } from '@/components/ui/levelrail-loader'

const ICON: Record<RailStatus, UiIcon> = {
  done: CircleCheckGlassIcon,
  running: LoaderCircleGlassIcon,
  failed: CircleAlertGlassIcon,
  warning: TriangleAlertGlassIcon,
  skipped: CircleMinusGlassIcon,
  pending: CircleDashedGlassIcon,
  canceled: BanGlassIcon,
}

const CLASS: Record<RailStatus, string> = {
  done: 'text-tone-success',
  running: 'text-tone-info lr-spin',
  failed: 'text-tone-danger',
  warning: 'text-tone-warning',
  skipped: 'text-tone-neutral',
  pending: 'text-muted-foreground',
  canceled: 'text-tone-neutral',
}

export function RailStatusIcon({
  status,
  className,
}: {
  status: RailStatus
  className?: string
}) {
  const Icon = ICON[status]
  return (
    <SpinIcon
      icon={Icon}
      className={cn('size-4 shrink-0', CLASS[status], className)}
      aria-hidden="true"
      data-status={status}
    />
  )
}

// ref: 6760563a653f
