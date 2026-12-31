import { lazy, Suspense, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import {
  KeyGlassIcon,
  RotateCcwGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import type { NextActionKind } from '../../lib/deployNextAction'
import type { RegistryLoginFixProps } from './RegistryLoginFix'
import { PortFix, type PortFixProps } from './PortFix'
import { FreeDiskFix, type FreeDiskFixProps } from './FreeDiskFix'
import { SwapRetryFix, type SwapRetryFixProps } from './SwapRetryFix'

const LicenseBlockFix = lazy(() =>
  import('../policy/LicenseBlockFix').then((m) => ({
    default: m.LicenseBlockFix,
  })),
)

const RegistryLoginFix = lazy(() =>
  import('./RegistryLoginFix').then((m) => ({ default: m.RegistryLoginFix })),
)

// Single recommended step for a failed deploy; the other actions stay in the row below.
export function DeployNextAction({
  kind,
  pending,
  rollbackImage,
  onLogs,
  onRollback,
  retryControl,
  registry,
  portFix,
  disk,
  swap,
  license,
}: {
  kind: NextActionKind
  pending: boolean
  rollbackImage?: string
  onLogs: () => void
  onRollback: () => void
  // The retry split button, so retry and rebuild live in one place.
  retryControl: ReactNode
  registry?: Omit<RegistryLoginFixProps, 'fallback'>
  portFix?: PortFixProps
  disk?: FreeDiskFixProps
  swap?: SwapRetryFixProps
  license?: { appName: string }
}) {
  const t = useUntypedNamespaceT('connectSetup')
  const icon =
    kind === 'logs' ? (
      <TerminalGlassIcon size="1.4em" aria-hidden="true" />
    ) : kind === 'rollback' ? (
      <RotateCcwGlassIcon size="1.4em" aria-hidden="true" />
    ) : (
      <KeyGlassIcon size="1.4em" aria-hidden="true" />
    )
  const label = t(`deployNext.${kind}.action`, { image: rollbackImage ?? '' })
  const registryLink = (
    <Button size="sm" render={<Link to="/settings/registry-credentials" />}>
      {icon}
      {label}
    </Button>
  )
  return (
    <div
      role="group"
      aria-label={t('deployNext.title')}
      className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-md border border-tone-warning-border bg-tone-warning-soft px-3 py-2"
    >
      <div className="min-w-0 flex-1">
        <p className="text-xs font-medium text-tone-warning">
          {t('deployNext.title')}
        </p>
        <p className="text-sm text-foreground">{t(`deployNext.${kind}.why`)}</p>
      </div>
      {kind === 'retry' || kind === 'fix' ? (
        retryControl
      ) : kind === 'license' ? (
        license ? (
          <Suspense fallback={null}>
            <LicenseBlockFix {...license} />
          </Suspense>
        ) : null
      ) : kind === 'port' ? (
        portFix ? (
          <PortFix {...portFix} />
        ) : null
      ) : kind === 'disk' ? (
        disk ? (
          <FreeDiskFix {...disk} />
        ) : null
      ) : kind === 'swap' ? (
        swap ? (
          <SwapRetryFix {...swap} />
        ) : null
      ) : kind === 'registry' || kind === 'ratelimit' ? (
        registry ? (
          <Suspense fallback={registryLink}>
            <RegistryLoginFix {...registry} fallback={registryLink} />
          </Suspense>
        ) : (
          registryLink
        )
      ) : (
        <Button
          type="button"
          size="sm"
          disabled={pending}
          onClick={kind === 'logs' ? onLogs : onRollback}
        >
          {icon}
          {label}
        </Button>
      )}
    </div>
  )
}

// ref: 03758291bf62
