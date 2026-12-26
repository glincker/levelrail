import { useRef, useState, type ComponentType, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArchiveRestoreGlassIcon,
  CircleCheckGlassIcon,
  RefreshCwGlassIcon,
  RotateCcwGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '../ui/button'
import { Checkbox } from '../ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { formatSize } from '@/lib/format'
import { cn } from '@/lib/utils'
import type { SelfUpgradePlan } from '../../queries/selfUpgrade'
import { shortVersion } from './updates/versionHistory'
import { VersionTimeline } from './updates/VersionTimeline'

/** ModalPoint is one step of an update modal: a large icon, a title and what it means. */
export function ModalPoint({
  Icon,
  title,
  warn = false,
  children,
}: {
  Icon: ComponentType<{ className?: string }>
  title: string
  warn?: boolean
  children: ReactNode
}) {
  return (
    <li className="flex items-start gap-3">
      <Icon
        className={cn(
          'mt-0.5 size-6 shrink-0',
          warn ? 'text-tone-warning' : 'text-brand',
        )}
      />
      <div className="min-w-0 flex-1 text-sm text-muted-foreground">
        <p className="text-base font-semibold text-foreground">{title}</p>
        {children}
      </div>
    </li>
  )
}

function Checks({ plan }: { plan: SelfUpgradePlan }) {
  const { t } = useTranslation('upgradeSafety')
  const migrations = plan.pending_migrations
  const passed = [
    plan.breaking.length === 0 ? t('change.noBreaking') : '',
    typeof migrations !== 'number'
      ? ''
      : migrations > 0
        ? t('change.migrations', { count: migrations })
        : t('change.noMigrations'),
    plan.disk?.known && plan.disk.ok
      ? t('checks.diskOk', {
          free: formatSize(plan.disk.free_bytes),
          needed: formatSize(plan.disk.required_bytes),
        })
      : '',
  ].filter(Boolean)
  if (passed.length === 0) return null
  return (
    <ul aria-label={t('checks.label')} className="space-y-1.5 text-sm">
      {passed.map((line) => (
        <li key={line} className="flex items-start gap-2">
          <CircleCheckGlassIcon
            aria-hidden="true"
            className="mt-0.5 size-4 shrink-0 text-tone-success"
          />
          {line}
        </li>
      ))}
    </ul>
  )
}

export function UpgradeConfirmDialog({
  open,
  onOpenChange,
  plan,
  pending,
  error,
  onConfirm,
  notice,
  confirmLabel,
  skipBackup = false,
  children,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  plan: SelfUpgradePlan
  pending: boolean
  error?: string
  onConfirm: (ack: string[]) => void
  notice?: ReactNode
  confirmLabel?: string
  skipBackup?: boolean
  /** Extra choices under the steps, such as the migration test and recovery. */
  children?: ReactNode
}) {
  const { t } = useTranslation(['updates', 'upgradeSafety'])
  const [acked, setAcked] = useState<Record<string, boolean>>({})
  const cancelRef = useRef<HTMLButtonElement>(null)
  const needAck = plan.breaking.filter((b) => b.requires_ack)
  const allAcked = needAck.every((b) => acked[b.id])

  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      expandable={false}
      title={t('upgradeNow.confirmTitle', { version: plan.target_version })}
      subtitle={t('upgradeNow.confirmDescription', {
        current: shortVersion(plan.current_version),
        target: plan.target_version,
      })}
      initialFocus={cancelRef}
    >
      <div className="grid gap-x-8 gap-y-6 overflow-hidden sm:grid-cols-[14rem_minmax(0,1fr)]">
        <div className="space-y-5 p-2">
          <VersionTimeline
            current={plan.current_version}
            next={{
              version: plan.target_version,
              label: t('timeline.available'),
              tone: 'ready',
            }}
          />
          <Checks plan={plan} />
        </div>
        <div className="min-w-0 space-y-5 text-sm">
          {notice}
          <ol className="space-y-4">
            {skipBackup ? (
              <ModalPoint
                Icon={TriangleAlertGlassIcon}
                title={t('points.backup.skipped')}
                warn
              >
                {t('upgradeSafety:skip.warning')}
              </ModalPoint>
            ) : (
              <ModalPoint
                Icon={ArchiveRestoreGlassIcon}
                title={t('points.backup.title')}
              >
                {t('upgradeNow.willBackup')}
              </ModalPoint>
            )}
            <ModalPoint
              Icon={RefreshCwGlassIcon}
              title={t('points.restart.title')}
            >
              <p>{t('upgradeNow.willRestart')}</p>
              {plan.downtime_seconds ? (
                <p>
                  {t('upgradeSafety:downtime.estimate', {
                    seconds: plan.downtime_seconds,
                  })}
                </p>
              ) : null}
            </ModalPoint>
            {skipBackup ? null : (
              <ModalPoint
                Icon={RotateCcwGlassIcon}
                title={t('points.undo.title')}
              >
                {t('upgradeNow.willRollback')}
              </ModalPoint>
            )}
          </ol>
          {plan.breaking.length > 0 ? (
            <div className="space-y-2">
              <p className="font-medium">{t('selfUpgrade.breakingTitle')}</p>
              <ul className="space-y-2">
                {plan.breaking.map((b) => (
                  <li key={b.id} className="flex items-start gap-2">
                    {b.requires_ack ? (
                      <Checkbox
                        id={`ack-${b.id}`}
                        checked={acked[b.id] === true}
                        onCheckedChange={(v) =>
                          setAcked((prev) => ({ ...prev, [b.id]: v === true }))
                        }
                      />
                    ) : null}
                    <label htmlFor={`ack-${b.id}`} className="min-w-0 flex-1">
                      <span className="font-mono text-xs text-muted-foreground">
                        {b.version}
                      </span>{' '}
                      {b.summary}
                    </label>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
          {children}
          {error ? (
            <p role="alert" className="text-destructive">
              {error}
            </p>
          ) : null}
        </div>
      </div>
      <ModalFooter>
        <Button
          ref={cancelRef}
          type="button"
          variant="outline"
          onClick={() => onOpenChange(false)}
        >
          {t('schedule.cancel')}
        </Button>
        <Button
          type="button"
          disabled={pending || !allAcked}
          onClick={() =>
            onConfirm(needAck.filter((b) => acked[b.id]).map((b) => b.id))
          }
        >
          {pending
            ? t('selfUpgrade.starting')
            : (confirmLabel ?? t('upgradeNow.confirm'))}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}
