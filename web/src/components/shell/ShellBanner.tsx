import { lazy, Suspense, useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useRouterState } from '@tanstack/react-router'
import { CircleAlertGlassIcon, WifiOffGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  dismissConnectionBanner,
  getConnectionSnapshot,
  retryNow,
  subscribeConnection,
} from '../../lib/connectionStore'
import { useDockerDegraded } from './useDockerDegraded'
import { LazyCleanUpDockerDialog } from '../LazyCleanUpDockerDialog'
import { ShellNotice } from './banners/ShellNotice'
import { StaleDataNotice } from './StaleDataNotice'
import { pickBanner } from './platformIssues'
import { snoozeNow, useSnoozed } from './snoozeStore'
import { usePlatformIssues } from './usePlatformIssues'

// Rare state, so its brand mark and help link stay out of first load.
const DockerDegradedBanner = lazy(() =>
  import('./DockerDegradedBanner').then((m) => ({
    default: m.DockerDegradedBanner,
  })),
)

export function ShellBanner() {
  const { t } = useTranslation('common', { useSuspense: false })
  const conn = useSyncExternalStore(
    subscribeConnection,
    getConnectionSnapshot,
    getConnectionSnapshot,
  )
  const issues = usePlatformIssues()
  const degraded = useDockerDegraded()
  const onDashboard = useRouterState({
    select: (s) => s.location.pathname === '/',
  })
  const { isSnoozed } = useSnoozed()
  const kind = pickBanner({
    offline: conn.offline,
    connectionDismissed: conn.dismissed,
    issues,
    isSnoozed,
  })

  if (kind === 'connection') {
    return (
      <ShellNotice
        kind="connection"
        tone="danger"
        icon={<WifiOffGlassIcon />}
        text={t('shell.banner.offline')}
        onDismiss={dismissConnectionBanner}
        action={
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="shrink-0"
            disabled={conn.probing}
            onClick={() => void retryNow()}
          >
            {t('shell.banner.retryNow')}
          </Button>
        }
      />
    )
  }
  if (degraded.active) {
    return (
      <Suspense fallback={null}>
        <DockerDegradedBanner state={degraded} />
      </Suspense>
    )
  }
  if (kind === 'docker') {
    return (
      <ShellNotice
        kind="docker"
        tone="danger"
        icon={<CircleAlertGlassIcon />}
        text={t('shell.banner.dockerDown')}
        onDismiss={() => snoozeNow('banner:docker-down', '1h')}
        action={
          <Button
            size="sm"
            variant="outline"
            className="shrink-0"
            render={<Link to="/nodes" />}
          >
            {t('shell.banner.viewNode')}
          </Button>
        }
      />
    )
  }
  // The dashboard renders its own disk Banner.
  if (kind === 'disk' && !onDashboard) {
    const detail = issues.find((i) => i.id === 'disk')?.detail ?? ''
    return (
      <ShellNotice
        kind="disk"
        tone="danger"
        icon={<CircleAlertGlassIcon />}
        text={
          detail
            ? t('shell.banner.diskFullDetail', { detail })
            : t('shell.banner.diskFull')
        }
        onDismiss={() => snoozeNow('banner:disk', '1d')}
        action={<LazyCleanUpDockerDialog />}
      />
    )
  }
  if (conn.staleSince !== null && !conn.offline) {
    return <StaleDataNotice since={conn.staleSince} />
  }
  return null
}
