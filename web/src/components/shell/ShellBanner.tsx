import { lazy, Suspense, useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useRouterState } from '@tanstack/react-router'
import {
  CircleAlertGlassIcon,
  WifiOffGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  dismissConnectionBanner,
  getConnectionSnapshot,
  retryNow,
  subscribeConnection,
} from '../../lib/connectionStore'
import { useDockerDegraded } from './useDockerDegraded'
import { LazyCleanUpDockerDialog } from '../LazyCleanUpDockerDialog'
import { pickBanner, type PlatformIssue } from './platformIssues'
import { snoozeNow, useSnoozed } from './snoozeStore'
import { usePlatformIssues } from './usePlatformIssues'

// Rare state, so its brand mark and help link stay out of first load.
const DockerDegradedBanner = lazy(() =>
  import('./DockerDegradedBanner').then((m) => ({
    default: m.DockerDegradedBanner,
  })),
)

// Shared shell warning: a compact floating card, severity carried by ring and icon.
export function FloatingBar({ children }: { children: React.ReactNode }) {
  return (
    <div
      role="alert"
      className="mx-3 mt-2 flex w-fit max-w-[calc(100%-1.5rem)] shrink-0 flex-nowrap items-center gap-2 self-center md:flex-wrap rounded-(--glinr-radius-card) bg-card py-1 pr-1 pl-3 text-sm text-foreground shadow-floating ring-1 ring-destructive/40 [&>[aria-hidden]]:text-tone-danger"
    >
      {children}
    </div>
  )
}

function Bar({
  icon,
  children,
  action,
  onDismiss,
}: {
  icon: React.ReactNode
  children: React.ReactNode
  action?: React.ReactNode
  onDismiss: () => void
}) {
  const { t } = useTranslation('common', { useSuspense: false })
  return (
    <FloatingBar>
      <span aria-hidden="true" className="[&_svg]:size-5">
        {icon}
      </span>
      <span className="min-w-0 font-medium break-words">{children}</span>
      {action}
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        className="shrink-0"
        aria-label={t('shell.banner.dismiss')}
        title={t('shell.banner.dismiss')}
        onClick={onDismiss}
      >
        <XGlassIcon size="1.4em" />
      </Button>
    </FloatingBar>
  )
}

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
  const find = (id: string): PlatformIssue | undefined =>
    issues.find((i) => i.id === id)

  if (kind === 'connection') {
    return (
      <Bar
        icon={<WifiOffGlassIcon size="1.4em" />}
        onDismiss={dismissConnectionBanner}
        action={
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={conn.probing}
            onClick={() => void retryNow()}
          >
            {t('shell.banner.retryNow')}
          </Button>
        }
      >
        {t('shell.banner.offline')}
      </Bar>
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
      <Bar
        icon={
          <CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />
        }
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
      >
        {t('shell.banner.dockerDown')}
      </Bar>
    )
  }
  // The dashboard renders its own disk Banner.
  if (kind === 'disk' && !onDashboard) {
    const detail = find('disk')?.detail ?? ''
    return (
      <Bar
        icon={
          <CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />
        }
        onDismiss={() => snoozeNow('banner:disk', '1d')}
        action={<LazyCleanUpDockerDialog />}
      >
        {detail
          ? t('shell.banner.diskFullDetail', { detail })
          : t('shell.banner.diskFull')}
      </Bar>
    )
  }
  return null
}
