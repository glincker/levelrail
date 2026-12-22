import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon, ArrowUpGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useIsRoot } from '../../hooks/useIsRoot'
import { controlPlaneDrQueryOptions } from '../../queries/controlPlaneDr'
import {
  preflightQueryOptions,
  updatesQueryOptions,
  type UpdatePreflight,
  type UpdateStatus,
} from '../../queries/updates'
import { displayVersion } from '../../lib/updateBehind'
import { formatRelativeTime } from '../../lib/relativeTime'
import {
  isBackupStale,
  preflightVerdict,
  type PreflightVerdict,
} from '../../lib/updateCardVerdict'
import { FLOATING_CARD } from './cardStyle'
import { ClipReveal } from '@/components/ui/ClipReveal'

const VERDICT_BADGE = {
  ready: 'success',
  warnings: 'warning',
  blocked: 'destructive',
} as const satisfies Record<PreflightVerdict['kind'], string>

export interface UpdateCardViewProps {
  info: UpdateStatus
  canUpgrade: boolean
  preflight?: UpdatePreflight
  lastBackupAt?: string
  now?: number
}

export function UpdateCardView({
  info,
  canUpgrade,
  preflight,
  lastBackupAt,
  now,
}: UpdateCardViewProps) {
  const { t } = useTranslation('dashboard')
  const latest = info.latest_version ?? ''
  if (!canUpgrade || !info.update_available || !latest) return null
  const verdict = preflight ? preflightVerdict(preflight) : null
  const blocked = verdict?.kind === 'blocked'
  const stale = isBackupStale(lastBackupAt, now)
  const verdictText =
    verdict === null
      ? t('updateCard.checking')
      : verdict.kind === 'ready'
        ? t('updateCard.ready')
        : verdict.kind === 'warnings'
          ? t('updateCard.warnings', { count: verdict.count })
          : verdict.reason
            ? t('updateCard.blocked', { reason: verdict.reason })
            : t('updateCard.blockedGeneric')
  const backupText = lastBackupAt
    ? t('updateCard.backupAge', {
        age: formatRelativeTime(lastBackupAt, now),
      })
    : t('updateCard.noBackup')
  return (
    <section
      aria-label={t('updateCard.label')}
      className={cn(
        FLOATING_CARD,
        'flex flex-wrap items-center gap-x-4 gap-y-2 px-3 py-2 sm:px-4',
      )}
    >
      <span className="flex items-center gap-2 text-sm font-medium">
        <ArrowUpGlassIcon aria-hidden="true" className="size-5" />
        <span className="flex items-center gap-1.5 tabular-nums">
          {displayVersion(info.current_version)}
          <ArrowRightGlassIcon aria-hidden="true" className="size-5" />
          <span className="sr-only">{t('updateStrip.to')}</span>
          {displayVersion(latest)}
        </span>
      </span>
      {verdict ? (
        <Badge
          variant={VERDICT_BADGE[verdict.kind]}
          className="max-w-full min-w-0 truncate"
        >
          <ClipReveal text={verdictText} />
          {verdictText}
        </Badge>
      ) : (
        <span className="text-xs text-muted-foreground">{verdictText}</span>
      )}
      <span
        data-stale={stale ? 'true' : 'false'}
        className={cn(
          'text-xs',
          stale ? 'font-medium text-tone-warning' : 'text-muted-foreground',
        )}
      >
        {backupText}
      </span>
      <span className="flex w-full flex-wrap items-center justify-end gap-2 sm:ml-auto sm:w-auto">
        {blocked ? (
          <>
            <span className="text-xs text-muted-foreground">
              {t('updateCard.disabledReason')}
            </span>
            <Button size="sm" disabled className="max-sm:min-h-8">
              {t('updateCard.upgrade')}
            </Button>
          </>
        ) : (
          <Link
            to="/settings/updates"
            className={cn(buttonVariants({ size: 'sm' }), 'max-sm:min-h-8')}
          >
            {t('updateCard.upgrade')}
          </Link>
        )}
      </span>
    </section>
  )
}

/** UpdateCard reuses the cached update, preflight and control plane backup queries. */
export function UpdateCard() {
  const isRoot = useIsRoot()
  const updates = useQuery({
    ...updatesQueryOptions(),
    retry: false,
    staleTime: 60 * 60_000,
  })
  const show = isRoot && updates.data?.update_available === true
  const preflight = useQuery({ ...preflightQueryOptions(), enabled: show })
  const dr = useQuery({ ...controlPlaneDrQueryOptions(), enabled: show })
  if (!updates.data) return null
  const lastBackupAt = dr.data?.last_backup_at
  return (
    <UpdateCardView
      info={updates.data}
      canUpgrade={isRoot}
      preflight={preflight.data}
      lastBackupAt={lastBackupAt}
    />
  )
}

// ref: a3b6adb5a8ca
