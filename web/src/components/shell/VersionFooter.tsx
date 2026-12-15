import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowUpGlassIcon } from '@thesvg/ui-react'
import { TONE, type Tone } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import type { ShellStatus } from '@/lib/shellStatus'
import { displayVersion } from '../../lib/updateBehind'
import { updatesQueryOptions } from '../../queries/updates'
import { useShellStatus } from './useShellStatus'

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
  // The update is its own line; the dot stays a health signal.
  const health = status === 'update' ? 'healthy' : status
  const version = current ? displayVersion(current) : null
  // A missing latest version must not hide the update line.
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
  // The dot is a signal, so it only shows when something needs a look.
  const showDot = health !== 'healthy' || update !== null
  const dotStatus = health !== 'healthy' ? health : 'update'
  const dotTone = health !== 'healthy' ? STATUS_TONE[health] : 'warning'
  return (
    <Link
      to="/settings/updates"
      aria-label={label}
      title={label}
      className="ml-10 flex h-5 w-fit max-w-[calc(100%-2.5rem)] cursor-pointer items-center gap-1.5 truncate rounded-sm font-mono text-xs leading-none text-muted-foreground transition-colors duration-150 ease-out hover:text-sidebar-foreground motion-reduce:transition-none focus-visible:ring-2 focus-visible:ring-sidebar-ring focus-visible:outline-none group-data-[collapsible=icon]:hidden"
    >
      {version ? <span className="shrink-0">{version}</span> : null}
      {showDot ? (
        <span
          data-testid="health-dot"
          data-status={dotStatus}
          aria-hidden="true"
          className={cn('size-1.5 shrink-0 rounded-full', TONE[dotTone].solid)}
        />
      ) : null}
      {update ? (
        <span
          data-testid="version-update"
          className="flex min-w-0 flex-1 items-center gap-1 font-sans"
        >
          <ArrowUpGlassIcon
            size="1.4em"
            aria-hidden="true"
            className={cn('size-3 shrink-0', TONE.warning.text)}
          />
          <span title={update} className="min-w-0 truncate">
            {update}
          </span>
        </span>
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
