import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  CircleXGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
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
    variant: VariantProps<typeof badgeVariants>['variant']
    icon: UiIcon
    text: string
  }
> = {
  ok: {
    variant: 'success',
    icon: CircleCheckGlassIcon,
    text: 'text-tone-success',
  },
  warn: {
    variant: 'warning',
    icon: CircleAlertGlassIcon,
    text: 'text-tone-warning',
  },
  fail: {
    variant: 'destructive',
    icon: CircleXGlassIcon,
    text: 'text-tone-danger',
  },
  unknown: {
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
  const { t } = useTranslation('fixit')
  const meta = STATUS_META[check.status]
  const statusLabel = t(`checkStatus.${check.status}`)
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
          {problem ? null : <span className="sr-only">, {statusLabel}</span>}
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
              {statusLabel}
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
