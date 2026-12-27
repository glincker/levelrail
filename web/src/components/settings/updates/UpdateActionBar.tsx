import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  ArchiveGlassIcon,
  ArrowUpGlassIcon,
  CalendarClockGlassIcon,
  CalendarXGlassIcon,
  EllipsisGlassIcon,
  HardDriveDownloadGlassIcon,
  PowerGlassIcon,
  RotateCcwGlassIcon,
  RotateCwGlassIcon,
  ScrollTextGlassIcon,
  SettingsGlassIcon,
  SquareGlassIcon,
  TerminalGlassIcon,
  WrenchGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLinkItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import type { ActionState } from '@/lib/upgradeControl'
import { AUTO_UPDATES_ID } from '@/lib/updatesAnchors'

/** The one next step; `none` when a notice or result below already offers it. */
export type PrimaryStep =
  | 'update'
  | 'pending'
  | 'check'
  | 'host'
  | 'fix'
  | 'backup'
  | 'disk'
  | 'recheck'
  | 'none'

export interface UpdateActionBarProps {
  primary: PrimaryStep
  /** Set while an update runs: only cancel and retry apply then. */
  running?: ActionState
  checking: boolean
  busy: boolean
  /** The quiet second action. */
  schedule?: { replacing: boolean; disabled: boolean; onClick: () => void }
  onCheck: () => void
  onUpdate: () => void
  onHostSteps: () => void
  onBackup: () => void
  onRecheck: () => void
  onCancelSchedule?: () => void
  onRollback?: () => void
  onCancel: () => void
  onRetry: () => void
  onRestart: () => void
  onViewLogs: () => void
}

function MenuEntry({
  icon,
  onClick,
  children,
}: {
  icon: ReactNode
  onClick: () => void
  children: ReactNode
}) {
  return (
    <DropdownMenuItem onClick={onClick}>
      {icon}
      {children}
    </DropdownMenuItem>
  )
}

// One primary action at a time and at most one quiet one; the rest live in the More menu.
export function UpdateActionBar({
  primary,
  running,
  checking,
  busy,
  schedule,
  onCheck,
  onUpdate,
  onHostSteps,
  onBackup,
  onRecheck,
  onCancelSchedule,
  onRollback,
  onCancel,
  onRetry,
  onRestart,
  onViewLogs,
}: UpdateActionBarProps) {
  const { t } = useTranslation('updates')
  return (
    <div
      role="group"
      aria-label={t('control.barLabel')}
      className="flex flex-wrap items-center gap-2"
    >
      {primary === 'update' || primary === 'pending' ? (
        <Button
          type="button"
          disabled={busy || primary === 'pending'}
          onClick={onUpdate}
        >
          <ArrowUpGlassIcon />
          {t('control.updateNow')}
        </Button>
      ) : null}
      {primary === 'host' || primary === 'fix' ? (
        <Button type="button" onClick={onHostSteps}>
          {primary === 'host' ? <TerminalGlassIcon /> : <WrenchGlassIcon />}
          {primary === 'host' ? t('control.hostSteps') : t('control.showFix')}
        </Button>
      ) : null}
      {primary === 'backup' ? (
        <Button type="button" disabled={busy} onClick={onBackup}>
          <ArchiveGlassIcon />
          {busy ? t('preflight.fix.backingUp') : t('preflight.fix.backupNow')}
        </Button>
      ) : null}
      {primary === 'disk' ? (
        <Link to="/settings/cleanup" className={buttonVariants()}>
          <HardDriveDownloadGlassIcon />
          {t('preflight.freeDisk')}
        </Link>
      ) : null}
      {primary === 'recheck' ? (
        <Button type="button" disabled={busy} onClick={onRecheck}>
          <RotateCwGlassIcon />
          {busy ? t('preflight.fix.rechecking') : t('preflight.fix.recheck')}
        </Button>
      ) : null}
      {primary === 'check' ? (
        <Button type="button" disabled={checking} onClick={onCheck}>
          <RotateCwGlassIcon
            className={checking ? 'motion-safe:animate-spin' : ''}
          />
          {checking ? t('status.checking') : t('status.checkNow')}
        </Button>
      ) : null}
      {running?.showRetry ? (
        <Button type="button" disabled={busy} onClick={onRetry}>
          <RotateCcwGlassIcon />
          {t('control.retry')}
        </Button>
      ) : null}
      {running?.showCancel ? (
        <Button
          type="button"
          variant="outline"
          disabled={busy || running.cancelling}
          onClick={onCancel}
        >
          <SquareGlassIcon />
          {running.cancelling ? t('control.cancelling') : t('control.cancel')}
        </Button>
      ) : null}
      {schedule ? (
        <Button
          type="button"
          variant="ghost"
          disabled={schedule.disabled}
          onClick={schedule.onClick}
        >
          <CalendarClockGlassIcon />
          {schedule.replacing
            ? t('schedule.reschedule')
            : t('control.schedule')}
        </Button>
      ) : null}
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label={t('control.more')}
            />
          }
        >
          <EllipsisGlassIcon />
        </DropdownMenuTrigger>
        <DropdownMenuContent aria-label={t('control.more')}>
          {running || primary === 'check' ? null : (
            <MenuEntry icon={<RotateCwGlassIcon />} onClick={onCheck}>
              {t('status.checkNow')}
            </MenuEntry>
          )}
          {onCancelSchedule ? (
            <MenuEntry icon={<CalendarXGlassIcon />} onClick={onCancelSchedule}>
              {t('schedule.cancelSchedule')}
            </MenuEntry>
          ) : null}
          <DropdownMenuLinkItem href={`#${AUTO_UPDATES_ID}`}>
            <SettingsGlassIcon />
            {t('quick.title')}
          </DropdownMenuLinkItem>
          <MenuEntry icon={<ScrollTextGlassIcon />} onClick={onViewLogs}>
            {t('control.viewLogs')}
          </MenuEntry>
          {onRollback ? (
            <MenuEntry icon={<RotateCcwGlassIcon />} onClick={onRollback}>
              {t('preflight.fix.openRollback')}
            </MenuEntry>
          ) : null}
          {running ? null : (
            <MenuEntry icon={<PowerGlassIcon />} onClick={onRestart}>
              {t('control.restartServer')}
            </MenuEntry>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}
