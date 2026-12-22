import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TONE, type Tone } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import type { ShellStatus } from '@/lib/shellStatus'
import { displayVersion } from '../../lib/updateBehind'
import { updatesQueryOptions } from '../../queries/updates'
import { useShellStatus } from './useShellStatus'
import { ClipReveal } from '@/components/ui/ClipReveal'

const STATUS_TONE: Record<ShellStatus, Tone> = {
  healthy: 'success',
  update: 'warning',
  degraded: 'warning',
  incident: 'danger',
  busy: 'info',
  unknown: 'neutral',
}

export function VersionFooterView({
  current,
  latest,
  updateAvailable,
  status,
}: {
  current: string | undefined
  latest: string | null | undefined
  updateAvailable: boolean
  status: ShellStatus
}) {
  const { t } = useTranslation()
  // The visible word follows health first; a pending update shows when healthy.
  const health = status === 'update' ? 'healthy' : status
  const version = current ? displayVersion(current) : null
  const update = updateAvailable
    ? latest
      ? t('shell.account.updateAvailable', { version: displayVersion(latest) })
      : t('shell.account.updateAvailableShort')
    : null
  const healthLabel = t(`shell.logoStatus.${health}`)
  const name = [t('shell.account.controlPlane'), version]
    .filter(Boolean)
    .join(' ')
  const label = [name, healthLabel, update].filter(Boolean).join('. ')
  // Never claim "up to date" before a latest version has been seen.
  const shown: ShellStatus | null =
    health !== 'healthy'
      ? health
      : update
        ? 'update'
        : latest
          ? 'healthy'
          : null
  return (
    <Link
      to="/settings/updates"
      aria-label={label}
      title={label}
      className="flex h-4 w-fit max-w-full cursor-pointer items-center gap-1.5 rounded-sm text-xs leading-4 text-muted-foreground transition-colors duration-150 ease-out hover:text-sidebar-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring focus-visible:outline-none motion-reduce:transition-none"
    >
      {version ? (
        <span className="min-w-0 truncate font-mono">
          <ClipReveal text={version} />
          {version}
        </span>
      ) : null}
      {shown ? (
        <>
          <span
            data-testid="health-dot"
            data-status={shown}
            aria-hidden="true"
            className={cn(
              'size-1.5 shrink-0 rounded-full',
              TONE[STATUS_TONE[shown]].solid,
            )}
          />
          <span
            data-testid="version-status"
            className="max-w-2/3 shrink-0 truncate"
          >
            {t(`shell.versionStatus.${shown}`)}
          </span>
        </>
      ) : null}
    </Link>
  )
}

export function VersionFooter() {
  const data = useQuery(updatesQueryOptions()).data
  const status = useShellStatus()
  return (
    <VersionFooterView
      current={data?.current_version}
      latest={data?.latest_version}
      updateAvailable={data?.update_available === true}
      status={status}
    />
  )
}
