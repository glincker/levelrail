import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { AppRowActions } from './AppRowActions'
import { Checkbox } from '@/components/ui/checkbox'
import type { AppListEntry, AppStatusSummary } from '../types/appDetail'
import {
  STATUS_DOT_COLOR,
  STATUS_TEXT_COLOR,
  isAsleepStatus,
} from '../lib/appStatus'
import { statusText } from '../lib/statusText'
import { AsleepStatus } from './apps/AsleepStatus'
import { RolloutPill } from './apps/RolloutPill'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { statusBucket } from '../lib/appsListView'
import { FailureReason } from './apps/AppFailure'
import { AppLogo, AppMetaChips } from './apps/AppMetaChips'
import {
  ErrorCell,
  LastDeployCell,
  P95Cell,
  TrafficSpark,
} from './apps/AppMetricCells'
import { AppQuickActions } from './apps/AppQuickActions'
import { useMediaQuery } from '../hooks/useMediaQuery'
import { useAppRowMetrics } from './apps/useAppRowMetrics'
import { ManagedByStackTag } from './stacks/ManagedByStackNotice'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Shared column grid for the sticky header (routes/apps/index.tsx) and
// every row. Traffic columns only exist from lg up.
export const APP_LIST_GRID =
  'grid grid-cols-[1.25rem_2rem_minmax(0,1fr)_5rem] lg:grid-cols-[1.25rem_2rem_minmax(0,1.6fr)_6rem_4.5rem_4rem_5rem_6.5rem] items-center gap-3'

export function AppRow({
  app,
  selected = false,
  onSelect,
}: {
  app: AppListEntry
  selected?: boolean
  onSelect?: (name: string, checked: boolean) => void
}) {
  const wide = useMediaQuery('(min-width: 1024px)')
  const metrics = useAppRowMetrics(app.name, wide)
  return (
    <div
      className={`${APP_LIST_GRID} group/row relative h-full w-full border-b border-border px-4 py-3 transition-colors hover:bg-muted/60`}
    >
      <span className="relative z-10 flex items-center">
        <Checkbox
          checked={selected}
          aria-label={`Select ${app.name}`}
          onCheckedChange={(checked) => {
            onSelect?.(app.name, checked)
          }}
        />
      </span>

      <AppLogo image={app.image} icon={app.icon} />

      <span className="flex min-w-0 flex-col justify-center gap-1">
        <Link
          to="/apps/$name"
          params={{ name: app.name }}
          className="truncate text-sm font-medium text-foreground after:absolute after:inset-0"
        >
          <ClipReveal text={app.name} />
          {app.name}
        </Link>
        <AppDescription text={app.description} />
        <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
          <StatusLabel status={app.status} since={app.sleep?.since} />
          <RolloutPill rollout={app.summary?.rollout} />
          <FailureReason status={app.status} name={app.name} />
          <AppMetaChips app={app} />
          <ManagedByStackTag stack={app.managed_by_stack} />
        </span>
      </span>

      <span className="hidden lg:block">
        <TrafficSpark metrics={metrics} name={app.name} />
      </span>
      <span className="hidden lg:block">
        <P95Cell metrics={metrics} />
      </span>
      <span className="hidden lg:block">
        <ErrorCell metrics={metrics} />
      </span>
      <span className="hidden lg:block">
        <LastDeployCell metrics={metrics} />
      </span>

      <span className="flex items-center justify-self-end">
        <AppQuickActions app={app} />
        <AppRowActions app={app} />
      </span>
    </div>
  )
}

// title gives mouse users the label as a tooltip; role="img" +
// aria-label carries the same text to screen readers.
export function StatusDot({ status }: { status: AppStatusSummary }) {
  useTranslation('statusText', { useSuspense: false })
  const label = statusText(status.label)
  const deploying = statusBucket({ status }) === 'deploying'
  return (
    <span
      className={cn(
        'relative size-2 shrink-0 rounded-full',
        deploying
          ? TONE.warning.solid
          : isAsleepStatus(status)
            ? TONE.info.solid
            : STATUS_DOT_COLOR[status.variant],
      )}
      role="img"
      aria-label={label}
      title={label}
    >
      {deploying ? (
        <span
          aria-hidden="true"
          className={cn(
            'absolute inset-0 animate-ping rounded-full opacity-70 motion-reduce:animate-none',
            TONE.warning.solid,
          )}
        />
      ) : null}
    </span>
  )
}

export function StatusLabel({
  status,
  since,
}: {
  status: AppStatusSummary
  since?: string
}) {
  const deploying = statusBucket({ status }) === 'deploying'
  useTranslation('statusText', { useSuspense: false })
  if (isAsleepStatus(status)) return <AsleepStatus since={since} />
  return (
    <span
      className="inline-flex items-center gap-1.5 text-xs"
      title={
        status.hint
          ? [status.message, status.hint].filter(Boolean).join(' ')
          : status.variant === 'muted'
            ? status.message
            : undefined
      }
    >
      <StatusDot status={status} />
      <span
        className={cn(
          'font-medium',
          deploying ? TONE.warning.text : STATUS_TEXT_COLOR[status.variant],
        )}
      >
        {statusText(status.label)}
      </span>
    </span>
  )
}

function AppDescription({ text }: { text?: string }) {
  const { t } = useTranslation('appRows')
  if (!text) return null
  return (
    <span
      className="max-w-full min-w-0 truncate text-xs text-muted-foreground"
      aria-label={t('description', { text })}
    >
      <ClipReveal text={text} />
      {text}
    </span>
  )
}

// Backs the route's pendingComponent so the skeleton matches
// APP_LIST_GRID and does not jump when real rows swap in.
export function RowSkeleton() {
  return (
    <div
      className={`${APP_LIST_GRID} border-b border-border px-4 py-3`}
      aria-hidden="true"
    >
      <div className="size-4 animate-pulse motion-reduce:animate-none rounded bg-muted" />
      <div className="size-8 animate-pulse motion-reduce:animate-none rounded-lg bg-muted" />
      <div className="h-4 w-32 animate-pulse motion-reduce:animate-none rounded bg-muted" />
      <div className="hidden h-4 w-20 animate-pulse motion-reduce:animate-none rounded bg-muted lg:block" />
      <div className="hidden h-4 w-12 animate-pulse motion-reduce:animate-none rounded bg-muted lg:block" />
      <div className="hidden h-4 w-10 animate-pulse motion-reduce:animate-none rounded bg-muted lg:block" />
      <div className="hidden h-4 w-14 animate-pulse motion-reduce:animate-none rounded bg-muted lg:block" />
      <div className="h-4 w-8 animate-pulse motion-reduce:animate-none justify-self-end rounded bg-muted" />
    </div>
  )
}
