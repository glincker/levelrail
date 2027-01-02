import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FlaskConicalGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { GlassTile } from '@/components/ui/glass-tile'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { StatusBadge } from '@/components/ui/status-badge'
import type { Tone } from '@/components/kit/tone'
import { formatDateTime } from '@/lib/formatDate'
import { formatDurationNs } from '@/lib/format'
import { useIsRoot } from '../../hooks/useIsRoot'
import { LoadError } from '../LoadError'
import {
  useCancelUpgradeRehearsal,
  useStartUpgradeRehearsal,
  useUpgradeRehearsal,
  type UpgradeRehearsal,
} from '../../queries/upgradeRehearsal'

const STATUS_TONE: Record<UpgradeRehearsal['status'], Tone> = {
  running: 'neutral',
  passed: 'success',
  failed: 'danger',
  refused: 'warning',
}

function Outcome({ result }: { result: UpgradeRehearsal }) {
  const { t } = useTranslation('upgradeRehearsal')
  const durations = [
    ['restore', result.restore_duration_ns],
    ['upgrade', result.upgrade_duration_ns],
    ['total', result.total_duration_ns],
  ] as const
  return (
    <div className="space-y-2 text-sm" role="status">
      <div className="flex flex-wrap items-center gap-2">
        <StatusBadge
          tone={STATUS_TONE[result.status]}
          label={t(`status.${result.status}`)}
        />
        <span className="font-mono break-all">
          {result.from_version} &rarr; {result.to_version}
        </span>
        <span className="text-muted-foreground">
          {formatDateTime(result.started_at)}
        </span>
      </div>
      {result.refusals?.map((refusal) => (
        <p key={refusal.code} className="break-words text-destructive">
          {refusal.reason}
        </p>
      ))}
      {result.failed_step ? (
        <p>
          {t('failedStep', {
            step: t(`step.${result.failed_step}`, {
              defaultValue: result.failed_step,
            }),
          })}
        </p>
      ) : null}
      {result.error ? (
        <p className="text-xs break-words text-destructive">{result.error}</p>
      ) : null}
      <div className="flex flex-wrap gap-x-4 text-muted-foreground">
        {durations.map(([label, ns]) =>
          ns ? (
            <p key={label}>
              {t(`duration.${label}`, { value: formatDurationNs(ns) })}
            </p>
          ) : null,
        )}
      </div>
      {result.cleanup_error ? (
        <p className="break-words text-destructive">
          {t('leftBehind', {
            copy: result.copy_name,
            error: result.cleanup_error,
          })}
        </p>
      ) : null}
    </div>
  )
}

/** Tries a major upgrade on a throwaway copy restored from the latest backup. */
export function UpgradeRehearsalPanel({ name }: { name: string }) {
  const { t } = useTranslation('upgradeRehearsal')
  const isRoot = useIsRoot()
  const latest = useUpgradeRehearsal(name)
  const start = useStartUpgradeRehearsal(name)
  const cancel = useCancelUpgradeRehearsal(name)
  const [version, setVersion] = useState('')

  if (latest.data === 'unavailable') return null
  if (latest.data === undefined && !latest.isError) return null

  const refused = start.data?.status === 'refused' ? start.data : undefined
  const result = refused ?? latest.data
  const running = result?.status === 'running'

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <GlassTile size="sm" tone="muted">
            <FlaskConicalGlassIcon />
          </GlassTile>
          {t('title')}
        </CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {latest.data === undefined ? (
          <LoadError
            error={latest.error}
            onRetry={() => void latest.refetch()}
          />
        ) : null}
        {isRoot ? (
          <form
            className="flex flex-wrap items-end gap-3"
            onSubmit={(e) => {
              e.preventDefault()
              cancel.reset()
              start.mutate(version.trim())
            }}
          >
            <label className="space-y-1 text-sm font-medium">
              {t('versionLabel')}
              <Input
                value={version}
                required
                inputMode="decimal"
                autoComplete="off"
                onChange={(e) => setVersion(e.target.value)}
                className="w-28 font-mono"
              />
            </label>
            <Button
              type="submit"
              variant="outline"
              disabled={start.isPending || running || version.trim() === ''}
            >
              {start.isPending ? t('starting') : t('start')}
            </Button>
            {running ? (
              <Button
                type="button"
                variant="outline"
                disabled={cancel.isPending}
                onClick={() => cancel.mutate()}
              >
                {t('cancel')}
              </Button>
            ) : null}
          </form>
        ) : (
          <p className="text-sm text-muted-foreground">{t('rootOnly')}</p>
        )}
        {[start.error, cancel.error].map((error) =>
          error ? (
            <p
              key={error.message}
              className="text-sm text-destructive"
              role="alert"
            >
              {error.message}
            </p>
          ) : null,
        )}
        {result ? (
          <Outcome result={result} />
        ) : latest.data === null ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : null}
        <p className="text-xs text-muted-foreground">{t('description')}</p>
      </CardContent>
    </Card>
  )
}

// ref: ae6bea013d73
