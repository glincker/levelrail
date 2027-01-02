import '../../../styles/upgradeMotion.css'
import { useEffect } from 'react'
import { Link, useRouterState } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  RefreshCwGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { toast } from '../../ui/toast'
import { useUpgradeStatus } from '../../../hooks/useUpgradeStatus'
import { usePrefersReducedMotion } from '../../../hooks/usePrefersReducedMotion'
import { clearUpgrade } from '../../../lib/upgradeTracker'
import { markSeen } from '../../../lib/upgradeSeen'
import { formatElapsed } from '../../../lib/upgradeTime'
import { updatesKeys } from '../../../queries/updates'
import { scaleClass } from './progressScale'

const COLLAPSE_MS = 2_500

// Global realtime bar: hidden when idle, never dismissible while running,
// collapses to a toast once the run ends.
export function UpgradeGlobalBar() {
  const { t } = useTranslation('updates')
  const s = useUpgradeStatus()
  const motion = !usePrefersReducedMotion()
  const queryClient = useQueryClient()
  // The Updates page shows the same run in full, so the bar would repeat it.
  const onPage = useRouterState({
    select: (r) => r.location.pathname === '/settings/updates',
  })
  const live = s.state === 'running' || s.state === 'reconnecting'
  const raw = s.attempt?.outcome
  const outcome = raw && raw !== 'running' ? raw : undefined
  const finished = s.state === 'finished'
  const stuck = s.stalled || s.slow
  const cancelling = s.cancelRequested

  useEffect(() => {
    if (finished)
      void queryClient.invalidateQueries({ queryKey: updatesKeys.all })
  }, [finished, queryClient])

  useEffect(() => {
    if (!finished) return
    const attemptId = s.attempt?.id ?? ''
    const id = window.setTimeout(() => {
      if (attemptId) markSeen('toast', attemptId)
      toast.add({
        title: t(`progress.end.${outcome ?? 'failed'}`, { version: s.target }),
        type:
          outcome === 'succeeded'
            ? 'success'
            : outcome === 'rolled_back'
              ? 'warning'
              : 'error',
      })
      clearUpgrade()
    }, COLLAPSE_MS)
    return () => window.clearTimeout(id)
  }, [finished, outcome, s.target, s.attempt?.id, t])

  if (s.state === 'idle' || onPage) return null
  const reconnecting = s.state === 'reconnecting'
  const ok = outcome === 'succeeded'
  const amber = (finished && !ok) || stuck
  const percent = finished ? 100 : s.view.percent
  const stage = cancelling
    ? t('control.cancelling')
    : s.stalled
      ? t('control.stuckShort')
      : s.slow
        ? t('control.slowShort')
        : finished
          ? t(`progress.end.${outcome ?? 'failed'}`, { version: s.target })
          : t(`status.state.${s.phase}`)
  const begin = s.startedAt ?? s.now

  return (
    <div
      className={cn(
        'sticky top-2 z-30 mx-3 mt-2 rounded-xl border bg-card px-3 py-2 text-sm shadow-card md:mx-6',
        amber
          ? 'border-tone-warning-border text-tone-warning'
          : 'border-tone-info-border',
        reconnecting && motion && 'upg-breathe',
      )}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        {finished ? (
          ok ? (
            <CircleCheckGlassIcon className="size-5 text-success" aria-hidden />
          ) : (
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden
            />
          )
        ) : stuck ? (
          <TriangleAlertGlassIcon
            className="size-6 text-tone-warning"
            aria-hidden
          />
        ) : (
          <RefreshCwGlassIcon
            className={cn(
              'size-5 text-primary',
              motion && 'animate-spin motion-reduce:animate-none',
            )}
            aria-hidden
          />
        )}
        <span className="font-medium">
          {t('pipeline.bar.title', { version: s.target })}
        </span>
        <span
          key={stage}
          className={cn('min-w-0 truncate', motion && 'upg-fade')}
          aria-live="polite"
        >
          {stage}
        </span>
        <span className="font-mono text-xs text-muted-foreground">
          {formatElapsed(s.now - begin)}
        </span>
        <Link
          to="/settings/updates"
          className="ml-auto text-xs font-medium text-primary underline underline-offset-2"
        >
          {t('pipeline.bar.view')}
        </Link>
      </div>
      <div
        role="progressbar"
        aria-label={t('pipeline.bar.title', { version: s.target })}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={percent ?? undefined}
        aria-valuetext={stage}
        className="relative mt-1.5 h-1 overflow-hidden rounded-full bg-muted"
      >
        <div
          className={cn(
            'h-full w-full origin-left rounded-full transition-transform duration-500',
            amber ? 'bg-tone-warning-solid' : 'bg-primary',
            percent === null
              ? cn(
                  'bg-[repeating-linear-gradient(45deg,var(--primary)_0_8px,transparent_8px_14px)]',
                  motion && !stuck && 'upg-stripe',
                )
              : scaleClass(percent),
          )}
        />
        {motion && live && !stuck ? (
          <div className="upg-sheen absolute inset-y-0 left-0 w-1/6 bg-gradient-to-r from-transparent via-white/60 to-transparent" />
        ) : null}
        {motion && finished && ok ? (
          <div className="upg-celebrate absolute inset-0 bg-gradient-to-r from-transparent via-white/80 to-transparent" />
        ) : null}
      </div>
    </div>
  )
}
