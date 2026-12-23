import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleXGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import type { PreflightReport, PreflightStatus } from '../types/preflight'
import type { RegistryLogin } from '../lib/registryLogin'

// Matches imageVolumeCheckPrefix (internal/preflight/image_volumes.go).
const IMAGE_VOLUME_PREFIX = 'image_volume:'

const STATUS_LABEL: Record<PreflightStatus, string> = {
  pass: 'Passed',
  warn: 'Warning',
  fail: 'Failed',
}

function StatusIcon({ status }: { status: PreflightStatus }) {
  if (status === 'pass') {
    return (
      <CircleCheckGlassIcon
        className="size-5 text-success"
        aria-hidden="true"
      />
    )
  }
  if (status === 'warn') {
    return (
      <CircleAlertGlassIcon
        className="size-5 text-warning"
        aria-hidden="true"
      />
    )
  }
  return (
    <CircleXGlassIcon className="size-5 text-destructive" aria-hidden="true" />
  )
}

// Renders one preflight run: each check with its outcome, reason and fix
// hint. Purely presentational so the app overview and the create flow share it.
export function PreflightReportList({
  report,
  onAddStorage,
  mountedPaths = [],
  login,
  onAddLogin,
}: {
  report: PreflightReport
  onAddStorage?: (path: string) => void
  mountedPaths?: string[]
  login?: RegistryLogin | null
  onAddLogin?: (host: string) => void
}) {
  const { t } = useTranslation('newApp')
  if (report.checks.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        Nothing to check yet. Fill in more of the form and run it again.
      </p>
    )
  }
  return (
    <ul className="space-y-2" aria-label="Preflight results">
      {report.checks.map((c) => (
        <li key={c.id} className="flex items-start gap-2 text-sm">
          <span className="mt-0.5">
            <StatusIcon status={c.status} />
            <span className="sr-only">{STATUS_LABEL[c.status]}</span>
          </span>
          <div>
            <p className="font-medium text-foreground">{c.name}</p>
            <p className="text-muted-foreground">{c.reason}</p>
            {c.fix && c.status !== 'pass' ? (
              <p className="text-xs text-foreground">{c.fix}</p>
            ) : null}
            {c.registry_host && login?.host === c.registry_host ? (
              <p className="text-xs text-foreground" role="status">
                {t('fields.registryAttached', { name: login.name })}
              </p>
            ) : c.registry_host && onAddLogin ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="mt-1"
                onClick={() => {
                  onAddLogin(c.registry_host ?? '')
                }}
              >
                {t('fields.registryAdd')}
              </Button>
            ) : null}
            {onAddStorage && c.id.startsWith(IMAGE_VOLUME_PREFIX) ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="mt-1"
                disabled={mountedPaths.includes(
                  c.id.slice(IMAGE_VOLUME_PREFIX.length),
                )}
                onClick={() => {
                  onAddStorage(c.id.slice(IMAGE_VOLUME_PREFIX.length))
                }}
              >
                {t('fields.storageAdd')}
              </Button>
            ) : null}
          </div>
        </li>
      ))}
    </ul>
  )
}
