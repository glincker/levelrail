import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  CircleXGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import type { VariantProps } from 'class-variance-authority'
import { Badge, type badgeVariants } from '@/components/ui/badge'
import type { DoctorCheck, DoctorCheckStatus } from '../queries/systemDoctor'
import { CheckDetail } from './CheckDetail'
import { InfoTip } from './kit/InfoTip'
import { cn } from '@/lib/utils'
import { SilenceMenu } from './attention/SilenceMenu'
import { useSnoozed } from './shell/snoozeStore'

const STATUS_META: Record<
  DoctorCheckStatus,
  {
    label: string
    variant: VariantProps<typeof badgeVariants>['variant']
    icon: UiIcon
    text: string
  }
> = {
  ok: {
    label: 'OK',
    variant: 'success',
    icon: CircleCheckGlassIcon,
    text: 'text-tone-success',
  },
  warn: {
    label: 'Warning',
    variant: 'warning',
    icon: CircleAlertGlassIcon,
    text: 'text-tone-warning',
  },
  fail: {
    label: 'Failed',
    variant: 'destructive',
    icon: CircleXGlassIcon,
    text: 'text-tone-danger',
  },
  unknown: {
    label: 'Not checked',
    variant: 'muted',
    icon: CircleMinusGlassIcon,
    text: 'text-muted-foreground',
  },
}

/** DoctorCheckRow is the full-detail rendering of one check: used on the system status page, where showing everything at once is the point. */
export function DoctorCheckRow({
  check,
  onRecheck,
}: {
  check: DoctorCheck
  onRecheck?: () => Promise<void> | void
}) {
  const meta = STATUS_META[check.status]
  const silenceKey = `doctor:${check.name}`
  const { isSnoozed } = useSnoozed()
  const silenced = isSnoozed(silenceKey)
  const StatusIcon = meta.icon
  const problem = check.status !== 'ok'
  return (
    <div className="px-4 py-2.5 text-sm">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <StatusIcon
          size="1.4em"
          aria-hidden="true"
          className={cn('shrink-0', silenced ? '' : meta.text)}
        />
        <p className="min-w-0 flex-1 font-medium wrap-anywhere text-foreground">
          {check.name}
          {problem ? null : <span className="sr-only">, {meta.label}</span>}
        </p>
        {problem ? (
          <div className="flex shrink-0 items-center gap-1">
            {check.status === 'unknown' ? null : (
              <SilenceMenu
                issueKey={silenceKey}
                severity={check.status === 'fail' ? 'critical' : 'warning'}
                title={check.name}
              />
            )}
            <Badge variant={silenced ? 'muted' : meta.variant}>
              {meta.label}
            </Badge>
          </div>
        ) : (
          <InfoTip compact label={check.name}>
            <p>{check.message}</p>
            {check.evidence ? (
              <p className="mt-2 whitespace-pre-line wrap-anywhere font-mono">
                {check.evidence}
              </p>
            ) : null}
          </InfoTip>
        )}
      </div>
      {problem ? (
        <div className="pl-7">
          <p className="mt-0.5 wrap-anywhere text-muted-foreground">
            {check.message}
          </p>
          {check.evidence ? (
            <p className="mt-0.5 whitespace-pre-line wrap-anywhere font-mono text-muted-foreground">
              {check.evidence}
            </p>
          ) : null}
          <CheckDetail check={check} onRecheck={onRecheck} />
        </div>
      ) : null}
    </div>
  )
}
