import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  ClockGlassIcon,
} from '@thesvg/ui-react'
import { StatusPill, type Tone } from '@/components/kit'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import {
  preflightQueryOptions,
  type UpgradeCheck,
  type UpgradeCheckStatus,
} from '@/queries/updates'
import { readableError } from './upgradePoints'

// Worst first; checks that do not apply stay in the full list.
const GROUPS: {
  status: Exclude<UpgradeCheckStatus, 'skipped'>
  tone: Tone
  Icon: typeof CircleCheckGlassIcon
  className: string
}[] = [
  {
    status: 'fail',
    tone: 'danger',
    Icon: CircleXGlassIcon,
    className: 'text-tone-danger',
  },
  {
    status: 'warn',
    tone: 'warning',
    Icon: CircleAlertGlassIcon,
    className: 'text-tone-warning',
  },
  {
    status: 'pending',
    tone: 'info',
    Icon: ClockGlassIcon,
    className: 'text-tone-info',
  },
  {
    status: 'unknown',
    tone: 'neutral',
    Icon: CircleAlertGlassIcon,
    className: 'text-muted-foreground',
  },
  {
    status: 'ok',
    tone: 'success',
    Icon: CircleCheckGlassIcon,
    className: 'text-tone-success',
  },
]

function CheckLine({
  check,
  group,
}: {
  check: UpgradeCheck
  group: (typeof GROUPS)[number]
}) {
  const { t } = useTranslation('updates')
  const passed = check.status === 'ok'
  return (
    <li
      className={cn(
        'flex min-w-0 items-start gap-2 text-sm',
        !passed && '@sm:col-span-2',
      )}
    >
      <group.Icon
        aria-hidden="true"
        className={cn('mt-0.5 size-4 shrink-0', group.className)}
      />
      <span className="min-w-0">
        <span className="sr-only">
          {t(`preflight.status.${check.status}`)}:{' '}
        </span>
        <span
          className={
            passed ? 'text-muted-foreground' : 'font-medium break-words'
          }
        >
          {check.name}
        </span>
        {!passed ? (
          <span className="block text-xs break-words text-muted-foreground">
            {check.hint || readableError(check.message)}
          </span>
        ) : null}
      </span>
    </li>
  )
}

/** SafetyPanel shows every upgrade check at a glance: problems with their hint, passes by name. */
export function SafetyPanel() {
  const { t } = useTranslation('updates')
  const { data, isPending, isError, refetch } = useQuery(
    preflightQueryOptions(),
  )
  if (isPending) return <Skeleton className="h-28 w-full" aria-hidden="true" />
  const checks = data?.checks ?? []
  if (isError || checks.length === 0) {
    return (
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">
          {t('preflight.unavailable')}
        </p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => void refetch()}
        >
          {t('preflight.retry')}
        </Button>
      </div>
    )
  }
  const groups = GROUPS.map((group) => ({
    group,
    checks: checks.filter((c) => c.status === group.status),
  })).filter((g) => g.checks.length > 0)
  return (
    <div className="@container space-y-3">
      <div className="flex flex-wrap gap-1.5">
        {groups.map(({ group, checks: list }) => (
          <StatusPill
            key={group.status}
            size="sm"
            tone={group.tone}
            label={`${list.length} ${t(`preflight.status.${group.status}`)}`}
          />
        ))}
      </div>
      <ul
        aria-label={t('preflight.checksLabel')}
        className="grid gap-x-4 gap-y-2 @sm:grid-cols-2"
      >
        {groups.flatMap(({ group, checks: list }) =>
          list.map((c) => <CheckLine key={c.code} check={c} group={group} />),
        )}
      </ul>
    </div>
  )
}

// ref: d360820d1b63
