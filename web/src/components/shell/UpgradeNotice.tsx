import { Link, useRouterState } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  RefreshCwGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useUpgradeStatus } from '../../hooks/useUpgradeStatus'
import { formatElapsed } from '../../lib/upgradeTime'
import { scaleClass } from '../settings/updates/progressScale'
import { UpgradeGlobalBar } from '../settings/updates/UpgradeGlobalBar'
import { ShellNotice } from './banners/ShellNotice'

/** The running upgrade as one shell notice. It stays until the run ends. */
export function UpgradeNotice() {
  return (
    <>
      {/* Kept mounted for its work when a run ends: the toast, the refetch and the reset. */}
      <div className="hidden">
        <UpgradeGlobalBar />
      </div>
      <UpgradeRow />
    </>
  )
}

function UpgradeRow() {
  const { t } = useTranslation('updates')
  const s = useUpgradeStatus()
  // The Updates page shows the same run in full, so the row would repeat it.
  const onPage = useRouterState({
    select: (r) => r.location.pathname === '/settings/updates',
  })
  if (s.state === 'idle' || onPage) return null
  const finished = s.state === 'finished'
  const raw = s.attempt?.outcome
  const outcome = raw && raw !== 'running' ? raw : 'failed'
  const ok = finished && outcome === 'succeeded'
  const amber = (finished && !ok) || s.stalled || s.slow
  const percent = finished ? 100 : s.view.percent
  const title = t('pipeline.bar.title', { version: s.target })
  const stage = s.cancelRequested
    ? t('control.cancelling')
    : s.stalled
      ? t('control.stuckShort')
      : s.slow
        ? t('control.slowShort')
        : finished
          ? t(`progress.end.${outcome}`, { version: s.target })
          : t(`status.state.${s.phase}`)
  return (
    <ShellNotice
      kind="upgrade"
      tone={amber ? 'warning' : ok ? 'success' : 'info'}
      icon={
        amber ? (
          <TriangleAlertGlassIcon />
        ) : ok ? (
          <CircleCheckGlassIcon />
        ) : (
          <RefreshCwGlassIcon />
        )
      }
      text={`${title}: ${stage}`}
      extra={
        <>
          <span className="sr-only" aria-live="polite">
            {stage}
          </span>
          <span
            role="progressbar"
            aria-label={title}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={percent ?? undefined}
            aria-valuetext={stage}
            className="block h-1.5 w-24 overflow-hidden rounded-full bg-muted max-sm:hidden"
          >
            <span
              className={cn(
                'block h-full w-full origin-left rounded-full transition-transform duration-500 motion-reduce:transition-none',
                amber ? 'bg-tone-warning-solid' : 'bg-primary',
                scaleClass(percent ?? 0),
              )}
            />
          </span>
          <span className="font-mono text-xs text-muted-foreground tabular-nums">
            {formatElapsed(s.now - (s.startedAt ?? s.now))}
          </span>
        </>
      }
      action={
        <Link
          to="/settings/updates"
          className={cn(
            buttonVariants({ variant: 'outline', size: 'sm' }),
            'shrink-0',
          )}
        >
          {t('pipeline.bar.view')}
        </Link>
      }
    />
  )
}

// ref: fdfe8d209863
