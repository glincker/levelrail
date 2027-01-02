import { Suspense, lazy, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { CircleAlertGlassIcon, CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { StatusBadge } from '@/components/ui/status-badge'
import { toast } from '@/components/ui/toast'
import { LoadError } from '../LoadError'
import type { Tone } from '@/components/kit/tone'
import { formatDateTime } from '@/lib/formatDate'
import { formatAge } from '@/lib/format'
import { formatDuration } from '@/lib/goDuration'
import {
  useRestoreProof,
  useRunAppDrill,
  type RestoreProofState,
} from '../../queries/restoreProof'

const CreateBackupTargetDialog = lazy(() =>
  import('../CreateBackupTargetDialog').then((m) => ({
    default: m.CreateBackupTargetDialog,
  })),
)

const STATE_TONE: Record<RestoreProofState, Tone> = {
  proven: 'success',
  stale: 'warning',
  failing: 'danger',
  never: 'warning',
  none: 'neutral',
  not_applicable: 'neutral',
}

// A started drill runs in the background, so the card re-reads for a while.
const WATCH_MS = Number(import.meta.env.VITE_RESTORE_PROOF_WATCH_MS) || 600_000

/** RestoreProofCard shows when the app's data was last restored in a drill. */
export function RestoreProofCard({ appName }: { appName: string }) {
  const { t, i18n } = useTranslation('restoreProof')
  const recoveryTime = (ms?: number) => {
    if (!ms) return t('notMeasured')
    return ms < 1000 ? `${ms} ms` : formatDuration(ms, i18n.language)
  }
  const dataWindow = (seconds?: number) => {
    if (seconds === undefined) return t('notMeasured')
    // The formatter prints nothing for a zero duration.
    return formatDuration(Math.max(seconds, 1) * 1000, i18n.language)
  }
  const [watching, setWatching] = useState(false)
  const proof = useRestoreProof(appName, watching)
  const run = useRunAppDrill(appName)
  const data = proof.data
  if (!data) {
    if (!proof.isError) return null
    return (
      <Card>
        <CardContent>
          <LoadError
            title={t('title')}
            error={proof.error}
            onRetry={() => void proof.refetch()}
          />
        </CardContent>
      </Card>
    )
  }
  if (data.state === 'none') {
    if (!data.local_only) return null
    return (
      <Card>
        <CardContent className="space-y-1">
          <h2 className="text-sm font-semibold text-foreground">
            {t('title')}
          </h2>
          <p className="text-sm text-muted-foreground">{t('localOnly')}</p>
          <Suspense fallback={null}>
            <CreateBackupTargetDialog />
          </Suspense>
        </CardContent>
      </Card>
    )
  }

  const Icon =
    data.state === 'proven' ? CircleCheckGlassIcon : CircleAlertGlassIcon
  const drillable = data.resources.filter((r) => r.latest_backup_id)

  return (
    <Card>
      <CardContent className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <h2 className="text-sm font-semibold text-foreground">
              {t('title')}
            </h2>
            <StatusBadge
              tone={STATE_TONE[data.state]}
              label={t(`state.${data.state}`)}
              icon={Icon}
            />
          </div>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={run.isPending || drillable.length === 0}
            onClick={() =>
              run.mutate(drillable, {
                onSuccess: (started) => {
                  setWatching(true)
                  window.setTimeout(() => setWatching(false), WATCH_MS)
                  toast.add({
                    title: t('started', { count: started }),
                    type: 'success',
                  })
                },
                onError: (error) =>
                  toast.add({
                    title: t('startFailed'),
                    description: error.message,
                    type: 'error',
                  }),
              })
            }
          >
            {t('run')}
          </Button>
        </div>
        {drillable.length === 0 ? (
          <div className="flex flex-wrap items-center gap-2">
            <p className="text-sm text-muted-foreground">{t('noBackup')}</p>
            <Button size="sm" variant="outline" render={<Link to="/backups" />}>
              {t('openBackups')}
            </Button>
          </div>
        ) : null}
        <p className="text-sm text-foreground">
          {data.last_proven_at
            ? t('summary', {
                date: formatDateTime(data.last_proven_at),
                proven: data.proven,
                total: data.total,
              })
            : t('summaryNone', { proven: data.proven, total: data.total })}
        </p>
        <p className="text-sm text-muted-foreground">
          {t(
            data.recovery_basis === 'sum_of_separate_restores'
              ? 'appRecoverySum'
              : 'appRecovery',
            { value: recoveryTime(data.recovery_ms) },
          )}{' '}
          {t('appDataWindow', {
            value: dataWindow(data.data_window_seconds),
          })}
        </p>
        <ul className="space-y-1 text-xs text-muted-foreground">
          {data.resources.map((r) => (
            <li
              key={`${r.kind}/${r.name}`}
              className="flex flex-wrap items-center gap-x-2"
            >
              <span className="text-foreground">
                {t(`kind.${r.kind}`, { defaultValue: r.kind })} {r.name}
              </span>
              <span>{t(`state.${r.state}`)}</span>
              {r.last_passed_at ? (
                <span>{formatDateTime(r.last_passed_at)}</span>
              ) : null}
              <span>
                {r.recovery_ms
                  ? t('recovery', {
                      value: recoveryTime(r.recovery_ms),
                      age: formatAge(r.recovery_at),
                    })
                  : t('recoveryNone')}
              </span>
              <span>
                {t('dataWindow', {
                  value: dataWindow(r.data_window_seconds),
                })}
              </span>
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}

// ref: 6a89976439c5
