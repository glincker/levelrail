import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  CircleAlertGlassIcon,
  ClockGlassIcon,
  RotateCwGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { CommandBlock } from '@/components/ui/code-block'
import { CopyButton } from '@/components/ui/copy-button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Summary } from '@/components/ui/summary'
import type { SelfUpgradeInstall, SelfUpgradePlan } from '@/queries/selfUpgrade'
import type { Blocker } from './upgradePoints'

// Server blocker codes with their own copy; others show the server's reason.
const INSTALL_BLOCKERS = [
  'no_socket',
  'socket_denied',
  'podman',
  'no_container_id',
  'unknown_container',
  'swarm',
  'kubernetes',
  'auto_remove',
  'shared_network',
  'data_not_on_volume',
  'nested_mount',
  'not_root',
  'no_systemd',
  'no_systemd_run',
] as const

const START_DOCKER = 'sudo systemctl start docker'

function Command({ label, code }: { label: string; code: string }) {
  return (
    <div className="space-y-1 pt-1.5">
      <p className="text-xs">{label}</p>
      <CommandBlock code={code} label={label} />
    </div>
  )
}

function FixRow({
  blocker,
  install,
  plan,
  backingUp,
  onBackup,
}: {
  blocker: Blocker
  install?: SelfUpgradeInstall
  plan?: SelfUpgradePlan
  backingUp: boolean
  onBackup: () => void
}) {
  const { t } = useTranslation('updates')
  const { reason, action, error } = blocker
  const pending = reason === 'publishing' || reason === 'work'
  const Icon = pending ? ClockGlassIcon : CircleAlertGlassIcon
  let title = t(`points.blocked.${reason}`)
  let line: string
  if (reason === 'self') {
    if (install?.blocker === 'not_root') title = t('fix.notRoot')
    if (
      install?.blocker === 'no_socket' ||
      install?.blocker === 'socket_denied'
    )
      title = t('fix.noSocket')
    const known = INSTALL_BLOCKERS.find((b) => b === install?.blocker)
    // The title already names the cause here, so the line says what to do.
    line =
      known === 'not_root'
        ? t('hero.hostOnly')
        : known
          ? t(`hero.why.${known}`)
          : ''
  } else if (reason === 'other') {
    title = blocker.name ?? title
    line = blocker.hint ?? ''
  } else {
    line = t(`fix.line.${reason}`)
  }
  const manual = install?.manual_command || plan?.command
  return (
    <li className="flex items-start gap-3 py-3 first:pt-0 last:pb-0">
      <Icon
        aria-hidden="true"
        className="mt-0.5 size-5 shrink-0 text-tone-warning"
      />
      <div className="min-w-0 flex-1 text-sm text-muted-foreground">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="min-w-0">
            <p className="font-medium text-foreground">{title}</p>
            {line ? <p>{line}</p> : null}
          </div>
          {action === 'backup' ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={backingUp}
              onClick={onBackup}
            >
              {backingUp
                ? t('preflight.fix.backingUp')
                : t('preflight.fix.backupNow')}
            </Button>
          ) : null}
          {action === 'disk' ? (
            <Link
              to="/settings/cleanup"
              className={buttonVariants({ size: 'sm', variant: 'outline' })}
            >
              {t('preflight.freeDisk')}
            </Link>
          ) : null}
        </div>
        {reason === 'docker' ? (
          <Command label={t('fix.command')} code={START_DOCKER} />
        ) : null}
        {action === 'host' && install?.fix_command ? (
          <Command label={t('hostSteps.fix')} code={install.fix_command} />
        ) : null}
        {action === 'host' && manual && manual !== install?.fix_command ? (
          <Command label={t('hostSteps.manual')} code={manual} />
        ) : null}
        {error ? (
          <details className="pt-1.5 text-xs">
            <Summary>{t('fix.showError')}</Summary>
            <div className="mt-1.5 flex items-start gap-2 rounded-md bg-muted p-2">
              <code className="max-h-28 min-w-0 flex-1 overflow-auto font-mono break-words whitespace-pre-wrap">
                {error}
              </code>
              <CopyButton value={error} aria-label={t('fix.copyError')} />
            </div>
          </details>
        ) : null}
      </div>
    </li>
  )
}

/** HostStepsDialog is the checklist of what stops the update, one row and one action each, with a single re-check. */
export function HostStepsDialog({
  open,
  onOpenChange,
  blockers,
  install,
  plan,
  backingUp,
  onBackup,
  rechecking,
  onRecheck,
  children,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  blockers: Blocker[]
  install?: SelfUpgradeInstall
  plan?: SelfUpgradePlan
  backingUp: boolean
  onBackup: () => void
  rechecking: boolean
  onRecheck: () => void
  /** Shown instead of the list, for the edge channel's image steps. */
  children?: ReactNode
}) {
  const { t } = useTranslation('updates')
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="md"
      title={
        blockers.length > 0
          ? t('fix.count', { count: blockers.length })
          : t('hostSteps.title')
      }
      subtitle={
        blockers.length > 0 ? t('fix.subtitle') : t('hostSteps.doneBody')
      }
    >
      {children ?? (
        <ul className="divide-y divide-foreground/8">
          {blockers.map((b) => (
            <FixRow
              key={b.id}
              blocker={b}
              install={install}
              plan={plan}
              backingUp={backingUp}
              onBackup={onBackup}
            />
          ))}
        </ul>
      )}
      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          onClick={() => onOpenChange(false)}
        >
          {t('hostSteps.close')}
        </Button>
        <Button type="button" disabled={rechecking} onClick={onRecheck}>
          <RotateCwGlassIcon />
          {rechecking
            ? t('preflight.fix.rechecking')
            : t('preflight.fix.recheck')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 2b0194a00342
